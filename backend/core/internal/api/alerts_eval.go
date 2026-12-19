package api

import (
	"context"
	"log"
	"sync"
	"time"

	"github.com/clickmaster4285/nexus_infrastructure/backend/core/internal/db/sqlc"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const alertEvalInterval = 15 * time.Second

// StartAlertEvaluator runs until ctx is cancelled. Safe to call once from main.
func StartAlertEvaluator(ctx context.Context, pool *pgxpool.Pool) {
	q := sqlc.New(pool)
	var mu sync.Mutex
	firstBad := map[string]time.Time{} // rule id → first continuous bad tick

	log.Printf("alert evaluator started (%s)", alertEvalInterval)
	t := time.NewTicker(alertEvalInterval)
	defer t.Stop()

	for {
		select {
		case <-ctx.Done():
			log.Printf("alert evaluator stopped")
			return
		case <-t.C:
			if err := evaluateOnce(ctx, q, &mu, firstBad); err != nil {
				log.Printf("alert evaluator: %v", err)
			}
		}
	}
}

func evaluateOnce(ctx context.Context, q *sqlc.Queries, mu *sync.Mutex, firstBad map[string]time.Time) error {
	rules, err := q.ListEnabledAlertRules(ctx)
	if err != nil {
		return err
	}
	for _, rule := range rules {
		if err := evaluateRule(ctx, q, rule, mu, firstBad); err != nil {
			log.Printf("alert evaluator: rule %s: %v", rule.ID.String(), err)
		}
	}
	return nil
}

func evaluateRule(ctx context.Context, q *sqlc.Queries, rule sqlc.AlertRule, mu *sync.Mutex, firstBad map[string]time.Time) error {
	row, err := q.LatestMetricValue(ctx, sqlc.LatestMetricValueParams{
		ResourceID: rule.ResourceID,
		Name:       rule.MetricName,
		Device:     "",
	})
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil // no recent point — leave open alert alone
		}
		return err
	}

	bad := row.Value > rule.Threshold
	ruleKey := rule.ID.String()

	mu.Lock()
	if !bad {
		delete(firstBad, ruleKey)
		mu.Unlock()
		return maybeResolve(ctx, q, rule, row.Value)
	}
	// duration gate
	need := time.Duration(0)
	if rule.DurationSeconds.Valid && rule.DurationSeconds.Int32 > 0 {
		need = time.Duration(rule.DurationSeconds.Int32) * time.Second
	}
	if need > 0 {
		if t0, ok := firstBad[ruleKey]; !ok {
			firstBad[ruleKey] = time.Now()
			mu.Unlock()
			return nil // waiting out duration
		} else if time.Since(t0) < need {
			mu.Unlock()
			return nil
		}
	}
	mu.Unlock()

	return maybeOpenOrTouch(ctx, q, rule, row.Value)
}

func maybeOpenOrTouch(ctx context.Context, q *sqlc.Queries, rule sqlc.AlertRule, value float64) error {
	existing, err := q.GetOpenAlertByRule(ctx, rule.ID)
	if err == nil {
		if existing.Status == "silenced" && existing.SilencedUntil.Valid && time.Now().After(existing.SilencedUntil.Time) {
			_, err = q.UnsilenceToFiring(ctx, sqlc.UnsilenceToFiringParams{
				ID:    existing.ID,
				Value: value,
			})
		} else {
			_, err = q.TouchOpenAlert(ctx, sqlc.TouchOpenAlertParams{
				ID:    existing.ID,
				Value: value,
			})
		}
		if err == nil {
			troubleState.Sync(ctx, q, rule.ResourceID)
		}
		return err
	}
	if err != pgx.ErrNoRows {
		return err
	}
	_, err = q.OpenAlert(ctx, sqlc.OpenAlertParams{
		RuleID:     rule.ID,
		ResourceID: rule.ResourceID,
		Severity:   rule.Severity,
		MetricName: rule.MetricName,
		Threshold:  rule.Threshold,
		Value:      value,
	})
	if err == nil {
		troubleState.Sync(ctx, q, rule.ResourceID)
	}
	return err
}

func maybeResolve(ctx context.Context, q *sqlc.Queries, rule sqlc.AlertRule, value float64) error {
	existing, err := q.GetOpenAlertByRule(ctx, rule.ID)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil
		}
		return err
	}
	// ResolvedBy left invalid → SQL COALESCE keeps existing resolved_by ("").
	_, err = q.ResolveAlert(ctx, sqlc.ResolveAlertParams{
		ID:    existing.ID,
		Value: value,
	})
	if err == nil {
		troubleState.Sync(ctx, q, rule.ResourceID)
	}
	return err
}

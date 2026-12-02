package api

import (
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/clickmaster4285/nexus_infrastructure/backend/core/internal/db/sqlc"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	maxQueryNames  = 20
	maxQueryRange  = 400 * 24 * time.Hour
	targetPoints   = 300
	defaultRange   = time.Hour
	rawMaxRange    = 6 * time.Hour
	minuteMaxRange = 7 * 24 * time.Hour
)

// pickMetricSource chooses the data source for a range and the bucket step:
// max(requested, source minimum, range/300 rounded up to a multiple of the
// minimum), so a series has at most about 300 points.
func pickMetricSource(rng, requestedStep time.Duration) (string, time.Duration) {
	var source string
	var min time.Duration
	switch {
	case rng <= rawMaxRange:
		source, min = "raw", 15*time.Second
	case rng <= minuteMaxRange:
		source, min = "1m", time.Minute
	default:
		source, min = "1h", time.Hour
	}
	roundUp := func(d time.Duration) time.Duration {
		return (d + min - 1) / min * min
	}
	step := min
	if auto := roundUp(rng / targetPoints); auto > step {
		step = auto
	}
	if requestedStep > 0 {
		if req := roundUp(requestedStep); req > step {
			step = req
		}
	}
	return source, step
}

type metricSeries struct {
	Name   string   `json:"name"`
	Device string   `json:"device"`
	Points [][2]any `json:"points"`
}

type metricsResponse struct {
	Source      string         `json:"source"`
	StepSeconds int            `json:"stepSeconds"`
	Series      []metricSeries `json:"series"`
}

// loadLiveResource parses {id} and 404s unless the resource exists and is live.
func loadLiveResource(q *sqlc.Queries, w http.ResponseWriter, r *http.Request) (pgtype.UUID, bool) {
	var id pgtype.UUID
	if err := id.Scan(chi.URLParam(r, "id")); err != nil {
		http.Error(w, "invalid resource id", http.StatusBadRequest)
		return id, false
	}
	if _, err := q.GetResource(r.Context(), id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			http.Error(w, "resource not found", http.StatusNotFound)
		} else {
			http.Error(w, "could not load resource", http.StatusInternalServerError)
		}
		return id, false
	}
	return id, true
}

func parseMetricNames(raw string) ([]string, string) {
	if strings.TrimSpace(raw) == "" {
		return nil, "names is required"
	}
	seen := map[string]bool{}
	var names []string
	for _, n := range strings.Split(raw, ",") {
		if n == "" || len(n) > maxMetricNameLen || !metricNamePattern.MatchString(n) {
			return nil, "invalid metric name"
		}
		if !seen[n] {
			seen[n] = true
			names = append(names, n)
		}
	}
	if len(names) > maxQueryNames {
		return nil, "too many names (max 20)"
	}
	return names, ""
}

func parseQueryTime(s string, def time.Time) (time.Time, bool) {
	if s == "" {
		return def, true
	}
	t, err := time.Parse(time.RFC3339, s)
	return t, err == nil
}

// GET /api/resources/{id}/metrics?names=a,b&from=&to=&step=
func handleResourceMetrics(pool *pgxpool.Pool) http.HandlerFunc {
	q := sqlc.New(pool)
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := loadLiveResource(q, w, r)
		if !ok {
			return
		}
		qs := r.URL.Query()
		names, msg := parseMetricNames(qs.Get("names"))
		if msg != "" {
			http.Error(w, msg, http.StatusBadRequest)
			return
		}
		to, ok1 := parseQueryTime(qs.Get("to"), time.Now())
		if !ok1 {
			http.Error(w, "invalid to", http.StatusBadRequest)
			return
		}
		from, ok2 := parseQueryTime(qs.Get("from"), to.Add(-defaultRange))
		if !ok2 {
			http.Error(w, "invalid from", http.StatusBadRequest)
			return
		}
		if !from.Before(to) {
			http.Error(w, "from must be before to", http.StatusBadRequest)
			return
		}
		if to.Sub(from) > maxQueryRange {
			http.Error(w, "range too large (max 400 days)", http.StatusBadRequest)
			return
		}
		var requested time.Duration
		if s := qs.Get("step"); s != "" {
			secs, err := strconv.Atoi(s)
			if err != nil || secs < 0 || secs > 400*24*3600 {
				http.Error(w, "invalid step", http.StatusBadRequest)
				return
			}
			requested = time.Duration(secs) * time.Second
		}
		source, step := pickMetricSource(to.Sub(from), requested)
		ctx := r.Context()
		stepIv := pgtype.Interval{Microseconds: step.Microseconds(), Valid: true}
		fromTs := pgtype.Timestamptz{Time: from, Valid: true}
		toTs := pgtype.Timestamptz{Time: to, Valid: true}

		type row struct {
			T            time.Time
			Name, Device string
			Value        float64
		}
		var rows []row
		var err error
		switch source {
		case "raw":
			var rs []sqlc.MetricSeriesRawRow
			rs, err = q.MetricSeriesRaw(ctx, sqlc.MetricSeriesRawParams{Step: stepIv, ResourceID: id, Names: names, From: fromTs, To: toTs})
			for _, x := range rs {
				rows = append(rows, row{x.T.Time, x.Name, x.Device, x.Value})
			}
		case "1m":
			var rs []sqlc.MetricSeries1mRow
			rs, err = q.MetricSeries1m(ctx, sqlc.MetricSeries1mParams{Step: stepIv, ResourceID: id, Names: names, From: fromTs, To: toTs})
			for _, x := range rs {
				rows = append(rows, row{x.T.Time, x.Name, x.Device, x.Value})
			}
		default:
			var rs []sqlc.MetricSeries1hRow
			rs, err = q.MetricSeries1h(ctx, sqlc.MetricSeries1hParams{Step: stepIv, ResourceID: id, Names: names, From: fromTs, To: toTs})
			for _, x := range rs {
				rows = append(rows, row{x.T.Time, x.Name, x.Device, x.Value})
			}
		}
		if err != nil {
			http.Error(w, "could not load metrics", http.StatusInternalServerError)
			return
		}

		// Group into series, ordered by the requested names then device.
		type key struct{ name, device string }
		byKey := map[key]*metricSeries{}
		var order []key
		for _, x := range rows {
			k := key{x.Name, x.Device}
			s := byKey[k]
			if s == nil {
				s = &metricSeries{Name: x.Name, Device: x.Device, Points: [][2]any{}}
				byKey[k] = s
				order = append(order, k)
			}
			s.Points = append(s.Points, [2]any{x.T.UTC().Format(time.RFC3339), x.Value})
		}
		series := make([]metricSeries, 0, len(order))
		for _, n := range names {
			var devs []string
			for _, k := range order {
				if k.name == n {
					devs = append(devs, k.device)
				}
			}
			sort.Strings(devs)
			for _, d := range devs {
				series = append(series, *byKey[key{n, d}])
			}
		}
		writeJSON(w, http.StatusOK, metricsResponse{Source: source, StepSeconds: int(step / time.Second), Series: series})
	}
}

type latestMetric struct {
	Name   string    `json:"name"`
	Device string    `json:"device"`
	Value  float64   `json:"value"`
	Time   time.Time `json:"time"`
}

// GET /api/resources/{id}/metrics/latest
func handleLatestMetrics(pool *pgxpool.Pool) http.HandlerFunc {
	q := sqlc.New(pool)
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := loadLiveResource(q, w, r)
		if !ok {
			return
		}
		rows, err := q.LatestMetrics(r.Context(), id)
		if err != nil {
			http.Error(w, "could not load metrics", http.StatusInternalServerError)
			return
		}
		out := make([]latestMetric, 0, len(rows))
		for _, x := range rows {
			out = append(out, latestMetric{x.Name, x.Device, x.Value, x.Time.Time.UTC()})
		}
		writeJSON(w, http.StatusOK, map[string]any{"values": out})
	}
}

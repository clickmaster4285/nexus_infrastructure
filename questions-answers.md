# Answers to questions.md: Phase 3a (agent + metrics)

Every answer points at the real code. Links open the file at the line.

> ⚠️ **First, a safety note.** Your `questions.md` contains a **real enrollment token** (`ryg5Sw…`). Until it expires (24 h after you created it), anyone who has it can enroll a machine into that site. Revoke it in the Install Agent dialog if you are not using it, and **don't commit `questions.md`** with the token inside.

---

## 1. What does the nexus-agent program contain?

It is one Go binary built from [backend/agent/](backend/agent/), a separate Go module, so the API binary doesn't carry its libraries.

| Folder                                                                          | Job                                                                                     |
| ------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------- |
| [cmd/nexus-agent/main.go](backend/agent/cmd/nexus-agent/main.go#L38-L54)         | The 4 commands: `enroll`, `run`, `install-service`, `version`                   |
| [internal/collect/metrics.go](backend/agent/internal/collect/metrics.go)         | Reads CPU, memory, disk, network and uptime every 15 s                                  |
| [internal/collect/inventory.go](backend/agent/internal/collect/inventory.go#L19) | Reads hostname, OS, kernel, CPU model, RAM, IPs and MACs (the "ID card" of the machine) |
| [internal/buffer/buffer.go](backend/agent/internal/buffer/buffer.go)             | In-memory queue: keeps samples the API hasn't accepted yet (max 10 min)                 |
| [internal/client/client.go](backend/agent/internal/client/client.go)             | Sends HTTP requests to the API                                                          |
| [internal/runner/runner.go](backend/agent/internal/runner/runner.go#L104-L177)   | The main loop: every 15 s collect → queue → send → handle errors                     |
| [internal/config/config.go](backend/agent/internal/config/config.go#L13-L19)     | Reads and writes the 3 files on disk (config, key, state)                               |
| [internal/service/service.go](backend/agent/internal/service/service.go)         | Installs it as a systemd service                                                        |
| [internal/wire/wire.go](backend/agent/internal/wire/wire.go)                     | The JSON shapes sent to and from the API (the "contract")                               |

## 2. Does it measure usage itself, or just read numbers the OS already measured?

**Mostly it reads what the Linux kernel already counts.** For two metrics it does a small calculation.

The kernel keeps counters in `/proc` and `/sys`. The library **gopsutil** reads those files for us.

| Metric                   | What the kernel gives                                                     | What the agent does                                                                                                                                                                                                         |
| ------------------------ | ------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Memory %, swap %         | Ready values (`/proc/meminfo`)                                          | Just reads them ([metrics.go:98-105](backend/agent/internal/collect/metrics.go#L98-L105))                                                                                                                                    |
| Disk % per mount         | Ready values (`statfs` call)                                            | Reads them and skips fake filesystems like tmpfs/overlay ([metrics.go:38-45](backend/agent/internal/collect/metrics.go#L38-L45), [107-122](backend/agent/internal/collect/metrics.go#L107-L122))                              |
| Load 1/5/15              | Ready values (`/proc/loadavg`)                                          | Just reads them ([metrics.go:92-96](backend/agent/internal/collect/metrics.go#L92-L96))                                                                                                                                      |
| **CPU %**          | Only a **counter**: "CPU time spent since boot" (`/proc/stat`)    | **Calculates**: (busy now − busy 15 s ago) ÷ (total now − total 15 s ago) × 100 ([metrics.go:66-69](backend/agent/internal/collect/metrics.go#L66-L69), [79-90](backend/agent/internal/collect/metrics.go#L79-L90)) |
| **Network bits/s** | Only a **counter**: "bytes received since boot" (`/proc/net/dev`) | **Calculates**: (bytes now − bytes 15 s ago) × 8 ÷ seconds ([metrics.go:59-64](backend/agent/internal/collect/metrics.go#L59-L64), [124-139](backend/agent/internal/collect/metrics.go#L124-L139))                   |

Because CPU % and network need a "previous" value, the **first sample after start has no CPU or network numbers**. That is expected ([metrics.go:71-72](backend/agent/internal/collect/metrics.go#L71-L72)).

## 3. Does the agent save the data on the server, or just read and send?

**It just reads and sends.** Metrics are **never written to disk** on the server.

- They sit only in **memory** (RAM) until the API says "OK, accepted" ([runner.go:143-157](backend/agent/internal/runner/runner.go#L143-L157): `Push`, then `Batch`, then send, then `Commit` removes them).
- If the API is down, memory holds up to **10 minutes** of samples ([runner.go:22](backend/agent/internal/runner/runner.go#L22)). Older ones are dropped ([buffer.go:59-71](backend/agent/internal/buffer/buffer.go#L59-L71)).
- If the agent itself restarts, that memory is lost. This is accepted for v1.

On disk it writes only **3 small files** ([config.go:13-17](backend/agent/internal/config/config.go#L13-L17)):

| File                                | Contains                                                   |
| ----------------------------------- | ---------------------------------------------------------- |
| `/etc/nexus-agent/config.yaml`    | API URL, interval, http allowed?                           |
| `/var/lib/nexus-agent/agent.key`  | Its secret key (permissions 0600: only its owner can read) |
| `/var/lib/nexus-agent/state.json` | agentId and resourceId (for humans and debugging)          |

## 4. What form/type is the data?

**JSON over HTTP.** The shapes are in [wire.go](backend/agent/internal/wire/wire.go#L7-L20). One request looks like this:

```json
POST /agent/v1/metrics
Authorization: Bearer <agent key>

{ "samples": [
  { "time": "2026-12-03T09:00:15Z",
    "values": [
      { "name": "cpu.usage_pct", "device": "",      "value": 12.5 },
      { "name": "disk.used_pct", "device": "/",     "value": 61.2 },
      { "name": "net.rx_bps",    "device": "eth0",  "value": 84000 }
    ] }
] }
```

In the database, **each value becomes one row**: `(time, resource_id, name, device, value)` ([migration:7-13](backend/core/migrations/20261203090000_timescale_metrics.sql#L7-L13)). This is a "narrow" table: a new metric later needs no new column, just a new `name`.

## 5. How does the agent get to the other server, where does it live, and how does it run?

```
dev PC                                  spare Linux PC
backend/agent/nexus-agent ──scp──►  ~/nexus-agent              (step 1: copy the file)
                                    sudo ./nexus-agent enroll   (step 2: join, writes 3 files)
                                    sudo ./nexus-agent install-service
                                       └─► /usr/local/bin/nexus-agent      (copied here)
                                       └─► user "nexus-agent" created
                                       └─► /etc/systemd/system/nexus-agent.service
                                       └─► systemctl enable --now  (starts now + at every boot)
```

- It gets there **by you copying it** with `scp`. Nexus has no download or auto-install, on purpose (non-goal for now).
- It lives at `/usr/local/bin/nexus-agent` ([service.go:16](backend/agent/internal/service/service.go#L16)).
- **systemd** runs `nexus-agent run` ([service.go:28](backend/agent/internal/service/service.go#L28)), restarts it 5 s after any crash ([service.go:29-30](backend/agent/internal/service/service.go#L29-L30)), and starts it at boot ([service.go:36](backend/agent/internal/service/service.go#L36)).
- `run` loads the config and key, then enters the loop ([main.go:124-139](backend/agent/cmd/nexus-agent/main.go#L124-L139)).

## 6. TimescaleDB: how was it off before, how is it on now, and where does it live?

**Off → on:**

- The Docker image was **already** `timescale/timescaledb` ([docker-compose.yml:3](docker-compose.yml#L3)), so the software was installed but **not switched on** in our database. That's why you saw `_timescaledb_*` schemas earlier ([LOCAL_INFRA.md:200](docs/LOCAL_INFRA.md#L200)).
- Our migration **switched it on**: `CREATE EXTENSION IF NOT EXISTS timescaledb;` ([migration:5](backend/core/migrations/20261203090000_timescale_metrics.sql#L5)). You ran that with goose.

**Separate DB or not?** **Same `nexus` database, same `public` schema.** Your `sites`, `resources`, `users` and so on are untouched normal tables. Only **one table** was turned into a hypertable: `metric_points` ([migration:16](backend/core/migrations/20261203090000_timescale_metrics.sql#L16)).

**Normal table vs hypertable:**

|                   | Normal table (`resources`)     | Hypertable (`metric_points`)                                                                             |
| ----------------- | -------------------------------- | ---------------------------------------------------------------------------------------------------------- |
| You query it      | Normal SQL                       | **Same** normal SQL                                                                                  |
| Stored as         | One big table                    | Automatically split into **1-day pieces ("chunks")**, hidden in the `_timescaledb_internal` schema |
| Deleting old data | `DELETE …` (slow, row by row) | Drops whole day-chunks (instant) via a **retention policy**                                          |
| Extras            | —                               | `time_bucket()` and **continuous aggregates** (auto-updated summaries)                             |

**The two roll-ups** ([aggregates migration](backend/core/migrations/20261203090100_metric_aggregates.sql)): `metric_points_1m` (one avg/min/max row per minute) and `metric_points_1h` (one per hour). They are filled by background jobs ([lines 34-42](backend/core/migrations/20261203090100_metric_aggregates.sql#L34-L42)). Charts pick one by time range ([metrics_query.go:30-40](backend/core/internal/api/metrics_query.go#L30-L40)): ≤ 6 h uses raw, ≤ 7 d uses 1m, longer uses 1h.

**Where in code:** migrations (above) · SQL in [queries/metrics.sql](backend/core/internal/db/queries/metrics.sql) · chart API in [metrics_query.go](backend/core/internal/api/metrics_query.go).

**How to look at it / manage it** (pgAdmin or psql):

```sql
SELECT * FROM timescaledb_information.hypertables;                 -- which tables are hypertables
SELECT chunk_name, range_start, range_end FROM timescaledb_information.chunks; -- the day pieces
SELECT job_id, proc_name, schedule_interval, config FROM timescaledb_information.jobs; -- retention + roll-up jobs
```

**To change something** (for example keep raw data 14 days instead of 7): write a **new goose migration** with `SELECT remove_retention_policy('metric_points'); SELECT add_retention_policy('metric_points', INTERVAL '14 days');`. Don't change it by hand in pgAdmin, or the next fresh database won't match.

## 7. Is the agent for one site, or one server in a site?

- **One agent = one server.** The DB enforces it: at most one live agent per server ([create_agents.sql:32](backend/core/migrations/20261203100000_create_agents.sql#L32)).
- **One token = one site.** A normal token can enroll **several** servers into that site until it expires. An **"attach" token** is for one specific server and works once only.

## 8. How is the token generated, and what keeps it secure?

**Generation** happens in [session.go:20-29](backend/core/internal/api/session.go#L20-L29), called from [enrollment_tokens.go:167](backend/core/internal/api/enrollment_tokens.go#L167):

1. 32 random bytes from `crypto/rand` (secure randomness from the OS).
2. Encoded as **base64url**, which gives the 43-character text you saw (`ryg5Sw…gD0`).
3. **SHA-256 hash** of that text. **Only the hash** is saved in `enrollment_tokens.token_hash` ([create_agents.sql:8](backend/core/migrations/20261203100000_create_agents.sql#L8)).
4. The plain token is returned **once** in the response ([enrollment_tokens.go:190](backend/core/internal/api/enrollment_tokens.go#L190)) and never again.

**"Each part" of the token:** it has **no parts**. Unlike a JWT, nothing is written inside it (no site, no date). It is pure randomness. All the information (site, expiry, label, who created it) is in the **database row**, which is found by hashing the token.

**Security measures:**

| Measure                                                                            | Where                                                                                                           |
| ---------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------- |
| 256 bits of randomness, so it can't be guessed                                     | [session.go:21-22](backend/core/internal/api/session.go#L21-L22)                                                 |
| Stored only as a hash, so a stolen DB doesn't reveal tokens                        | [session.go:26-27](backend/core/internal/api/session.go#L26-L27)                                                 |
| Expires: default 24 h, allowed 1–168 h                                            | [enrollment_tokens.go:97-104](backend/core/internal/api/enrollment_tokens.go#L97-L104)                           |
| Only a logged-in user can create one (cookie `requireAuth`)                      | [router.go:39-40](backend/core/internal/api/router.go#L39-L40)                                                   |
| Can be revoked any time                                                            | `handleRevokeEnrollmentToken`, [enrollment_tokens.go:215](backend/core/internal/api/enrollment_tokens.go#L215) |
| Attach token: refused if the server already has an agent or an unused attach token | [enrollment_tokens.go:144-164](backend/core/internal/api/enrollment_tokens.go#L144-L164)                         |
| Usage counted (`uses` column)                                                    | [create_agents.sql:12](backend/core/migrations/20261203100000_create_agents.sql#L12)                             |

**Usage:** it is used **only** in `enroll`, once per server, to get that server's key. After that the token is not needed.

## 9. What is each command for?

| Command                                                                                  | Run where | What it does                                                                                                                                                                                                                                                                                                                                                                                                          |
| ---------------------------------------------------------------------------------------- | --------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `scp nexus-agent <user>@<host>:~`                                                      | dev PC    | Copies the binary to the server's home folder over SSH. `<user>@<host>` = your login on the spare PC, e.g. `dev@192.168.88.50`                                                                                                                                                                                                                                                                                    |
| `sudo ./nexus-agent enroll --url http://192.168.88.36:5000 --token … --insecure-http` | server    | **Joins Nexus.** Reads `/etc/machine-id`, collects inventory, sends both with the token to `/agent/v1/enroll`, and saves the returned key and the config ([main.go:78-122](backend/agent/cmd/nexus-agent/main.go#L78-L122)). `sudo` because it writes to `/etc` and `/var/lib`. `--insecure-http` = "I accept plain http on the LAN" ([main.go:60-76](backend/agent/cmd/nexus-agent/main.go#L60-L76)) |
| `sudo ./nexus-agent install-service`                                                   | server    | Creates user `nexus-agent`, copies the binary to `/usr/local/bin`, writes the systemd unit and starts it ([service.go:50-81](backend/agent/internal/service/service.go#L50-L81))                                                                                                                                                                                                                                   |

The dialog builds these lines in [install-agent-dialog.tsx:183-185](frontend/src/components/agents/install-agent-dialog.tsx#L183-L185).

## 10. How do both sides know who they are talking to? Request/response, security layers

**The agent knows the API** by the **URL saved in `config.yaml`** during enroll. It always talks to that address.

**The API knows the agent** by the **key** in every request:

```
Authorization: Bearer 3Jk9…   ← set in client.go:44-46
```

[client.go:44-46](backend/agent/internal/client/client.go#L44-L46) adds the header. On the API side, [agent_auth.go:46-62](backend/core/internal/api/agent_auth.go#L46-L62) does this:

1. Takes the key from the header.
2. Hashes it with SHA-256.
3. Looks the hash up: "a **live** (not revoked) agent whose server is **not deleted**" ([agents.sql:59-63](backend/core/internal/db/queries/agents.sql#L59-L63)).
4. Found → it now knows `agentId`, `resourceId` and `siteId`, and attaches them to the request ([agent_auth.go:72](backend/core/internal/api/agent_auth.go#L72)). Not found → **401**.

**Request → response:**

| Agent sends  | API answers                            | Agent reacts ([runner.go:155-176](backend/agent/internal/runner/runner.go#L155-L176)) |
| ------------ | -------------------------------------- | ------------------------------------------------------------------------------------ |
| POST metrics | `200 {"accepted": 25, "dropped": 0}` | Removes them from the buffer                                                         |
|              | `401`                                | "key rejected", waits 60 s, checks whether the key file changed                      |
|              | `400` (bad data)                     | Throws that batch away (sending it again would fail again)                           |
|              | `5xx` / no connection                | Keeps the data, retries after 1 s, 2 s, 4 s … up to 60 s                            |

**Security layers today:** secret per-agent key · stored hashed · revocable · deleted server = 401 · request size limit 1 MB, ≤ 5000 values ([agent_ingest.go:145](backend/core/internal/api/agent_ingest.go#L145), [154](backend/core/internal/api/agent_ingest.go#L154)) · names and values validated ([159-170](backend/core/internal/api/agent_ingest.go#L159-L170)).

**Missing today (known, on purpose for the LAN):** **HTTPS.** Over plain http, someone on the same network could read the key, and the agent can't prove it is talking to the real API. Before any real server we put HTTPS in front. Then the certificate proves the API's identity and everything is encrypted ([main.go:73](backend/agent/cmd/nexus-agent/main.go#L73) already refuses http without the flag).

## 11. "Offline" after 60 s: how to find the cause and fix it

**How it's decided:** in the **browser**, not the server. If `source = agent` and `lastSeenAt` is more than 60 s ago, the badge shows ([metricStats.ts:10](frontend/src/utils/metricStats.ts#L10), [60-64](frontend/src/utils/metricStats.ts#L60-L64)). `lastSeenAt` is updated by every accepted agent request (at most every 10 s, [agent_auth.go:64-71](backend/core/internal/api/agent_auth.go#L64-L71), [agents.sql:71-75](backend/core/internal/db/queries/agents.sql#L71-L75)).

**Diagnosis on the server, in order:**

```bash
systemctl status nexus-agent          # 1. is it running?
journalctl -u nexus-agent -n 50       # 2. what does it say?
```

| You see                                            | Cause                                                                     | Fix                                                                              |
| -------------------------------------------------- | ------------------------------------------------------------------------- | -------------------------------------------------------------------------------- |
| `inactive (dead)` / `failed`                   | Agent stopped or crashing                                                 | `sudo systemctl start nexus-agent`, then read the journal for the crash reason |
| `agent key rejected (revoked or server deleted)` | Key revoked in UI, or server deleted                                      | Create a new token → `sudo nexus-agent enroll …` again                       |
| `send failed (N buffered), retrying in …`       | API down, or network/firewall between them                                | Check the API runs; on the server run `curl http://192.168.88.36:5000/…`      |
| `API dropped N points outside its time window`   | Server clock wrong by > 5 min                                             | Fix time sync: `timedatectl`, enable NTP                                       |
| `load config (run enroll first)`                 | Enroll never ran or files missing                                         | Run enroll                                                                       |
| Running, no errors, still offline                  | Look at the dev side: API reachable? Browser looking at the right server? | `curl` the API, reload the page                                                |

When it reports again, the badge disappears on the next refresh (15 s). Turning "offline" into a real **alert** is Step 3b.

## 12. Token vs key, deeper

|              | **Enrollment token**      | **Agent key**                                                                            |
| ------------ | ------------------------------- | ---------------------------------------------------------------------------------------------- |
| Analogy      | Visitor pass at reception       | Employee ID card                                                                               |
| Made by      | An admin, in the UI             | The API, during enroll ([agent_auth.go:20-22](backend/core/internal/api/agent_auth.go#L20-L22)) |
| Belongs to   | A **site**                | **One server**                                                                           |
| Lives        | Hours (default 24 h)            | Until revoked                                                                                  |
| Used for     | One thing: `/agent/v1/enroll` | Every metrics/inventory request                                                                |
| Who sees it  | The admin (copy/paste)          | Nobody: it goes straight from API to `agent.key`                                             |
| Stored in DB | Hash only                       | Hash only                                                                                      |

**Why two things and not one:**

1. **Safety of copy/paste.** The token travels through humans (screen, clipboard, chat, *a questions.md file*). It will leak sometimes, so it must be short-lived. The key never passes through a human.
2. **Revoke one server.** If all servers used the same token, cutting off one would cut off all. Each server's own key can be revoked alone ([DELETE /api/resources/:id/agent](backend/core/internal/api/enrollment_tokens.go#L287)).
3. **Identity.** The key is tied to one `resource_id` in the `agents` row. The token only says "you may join this site", not *which* server you are.

## 13. The rules, explained

1. **The agent always calls the API, never the other way.** See Q17.
2. **No root, no open port.** See Q16.
3. **One server can't write another server's data.** See Q14.
4. **Old data deletes itself.** See Q15.
5. **Secrets stored only as hashes.** The DB has `token_hash` and `key_hash`, never the real values ([create_agents.sql:8](backend/core/migrations/20261203100000_create_agents.sql#L8), [23](backend/core/migrations/20261203100000_create_agents.sql#L23)). When a request comes in, we hash what was sent and compare. A DB leak gives the attacker only hashes, which can't be turned back into keys.

## 14. How is "one server can't write another's data" enforced? How does "who you are" come from the key?

Look at what the agent **sends**: [wire.go:18-20](backend/agent/internal/wire/wire.go#L18-L20). `MetricsRequest` has **only `samples`**. There is **no field for a server id at all**, so the agent *cannot even say* "this is for server X".

Then on the API:

1. `requireAgent` hashes the key → DB lookup → gets `ResourceID` **from the database row** → puts it on the request ([agent_auth.go:52](backend/core/internal/api/agent_auth.go#L52), [62](backend/core/internal/api/agent_auth.go#L62), [72](backend/core/internal/api/agent_auth.go#L72)).
2. The metrics handler reads it back ([agent_ingest.go:140](backend/core/internal/api/agent_ingest.go#L140)) and writes **every row** with that id: `ResourceID: id.ResourceID` ([agent_ingest.go:185](backend/core/internal/api/agent_ingest.go#L185)).

So the only way to write data for server B is to **have server B's key**. Each server has a different key, and keys are only handed out by enroll.

## 15. "Old data deletes itself": which data?

**Only the metric numbers** (CPU, memory, disk, network) **in the Nexus database**:

| Table                               | Kept    | Where set                                                                        |
| ----------------------------------- | ------- | -------------------------------------------------------------------------------- |
| `metric_points` (raw, every 15 s) | 7 days  | [migration:23](backend/core/migrations/20261203090000_timescale_metrics.sql#L23)  |
| `metric_points_1m` (per minute)   | 90 days | [aggregates:73](backend/core/migrations/20261203090100_metric_aggregates.sql#L73) |
| `metric_points_1h` (per hour)     | 1 year  | [aggregates:74](backend/core/migrations/20261203090100_metric_aggregates.sql#L74) |

So a 30-day chart still works after the raw data is gone, because it reads the 1h or 1m tables. **Not deleted:** servers, sites, users, agents, tokens. Nothing is deleted on the monitored server either (it stores no metrics, see Q3).

## 16. No root and no open port: how can it still work?

- **Reading `/proc` and `/sys` doesn't need root.** Any normal user on Linux can read CPU, memory, disk and network counters. So `run` works as the plain user `nexus-agent` ([service.go:27](backend/agent/internal/service/service.go#L27)).
- **Root is needed only once**, for `enroll` and `install-service`, because they write to `/etc`, `/var/lib` and systemd.
- **Extra locks** in the unit file: `NoNewPrivileges` (can never become root), `ProtectSystem=strict` (the whole OS is read-only for it), except its own folder `/var/lib/nexus-agent` ([service.go:31-33](backend/agent/internal/service/service.go#L31-L33)).
- **No open port:** a program that only **makes** outgoing connections doesn't listen on anything. Nobody can connect *to* the agent, so there is nothing to attack from the network. See Q17 for how replies still get back.

**Why it matters:** if someone ever found a bug in the agent, they would get a powerless user who can't change the system, instead of root.

## 17. "The agent always calls the API": how does two-way communication work then?

It works exactly like your **browser and a website**. The browser opens the connection, and the website's answer comes back **on that same connection**. The website never "calls" your PC.

```
spare PC (agent)                                dev PC (API :5000)
   │ ── opens TCP connection to 192.168.88.36:5000 ──►│
   │ ── POST /agent/v1/metrics + key + JSON ─────────►│ checks key, saves rows
   │ ◄─────────────── 200 {"accepted":25} ────────────│ reply on the same connection
   (repeat every 15 s, client.go:34-70)
```

So "the API never connects into a server" means **the API never starts** a connection. It still **answers**, and answers are how information flows back (for example the interval in the enroll reply, [wire.go:56-61](backend/agent/internal/wire/wire.go#L56-L61)).

**Why this way:** servers need **no inbound firewall rule** and can sit behind NAT. The only thing that must be reachable is the Nexus API. **Trade-off:** the API can't push a command to the agent instantly. It has to wait for the next call (every 15 s), and could later put instructions in its reply.

## 18. Check-yourself answer: why a key after the token, and why the API ignores any server id the agent sends?

- **Key after token:** the token is a short-lived, shareable *permission to join a site*. The key is the server's own permanent, secret, individually revocable *identity*. See Q12.**Server id never trusted:** anything inside a request body can be typed by anyone holding a key. If the API trusted a `resourceId` in the body, server A could send data "for server B". So the API takes the id **only from its own database**, found via the key (Q14). The agent's word is never used for *who it is*. Only the key is.

---

## 19. The life of one sample: 15 s → raw rows → 1-minute row → 1-hour row

Real data from TESTING SERVER (`testserver`, resource `f1a5dc4c…`), 2026-12-07, times in PKT.

### Step 1: every 15 s the agent measures (on the VM)

The agent asks the Linux kernel for its counters (see §2) and turns them into **one sample**: one time plus a list of values. Real sample from 13:18:59, 17 values:

| name                               | device           | value                  |
| ---------------------------------- | ---------------- | ---------------------- |
| cpu.usage_pct                      |                  | 0.334                  |
| mem.used_pct                       |                  | 24.174                 |
| mem.used_bytes / mem.total_bytes   |                  | 416333824 / 1722204160 |
| disk.used_pct                      | `/`            | 22.622                 |
| disk.used_pct                      | `/boot`        | 5.230                  |
| disk.used_bytes / disk.total_bytes | `/`, `/boot` | …                     |
| net.rx_bps / net.tx_bps            | `enp1s0`       | 329.8 / 1509.8         |
| load.1 / load.5 / load.15          |                  | 0.09 / 0.60 / 0.64     |
| swap.used_pct                      |                  | 0                      |
| uptime.seconds                     |                  | 14363                  |

The sample goes into the agent's in-RAM queue ([buffer.go:20](backend/agent/internal/buffer/buffer.go#L20)).

### Step 2: the agent sends it (VM → API)

```
POST http://192.168.88.36:5000/agent/v1/metrics
Authorization: Bearer <this agent's key>          ← client.go:45
Content-Type: application/json

{ "samples": [
    { "time": "2026-12-07T08:18:59.127Z",
      "values": [
        { "name": "cpu.usage_pct", "device": "",      "value": 0.334 },
        { "name": "disk.used_pct", "device": "/",     "value": 22.622 },
        … 15 more …
      ] }
] }
```

Shape: [wire.go](backend/agent/internal/wire/wire.go) (`MetricsRequest` → `Sample` → `Value`). Normally one sample per POST; after an outage, many queued samples in one POST (up to 5 000 values).

The API reads the key → finds which agent and which server it belongs to ([agent_auth.go](backend/core/internal/api/agent_auth.go)), never trusting a server id from the body. Reply: `{"accepted": 17, "dropped": 0}`. Only then does the agent remove the sample from its queue.

### Step 3: in the database, raw table `metric_points`

The API turns **each value into one row** ([agent_ingest.go:175-193](backend/core/internal/api/agent_ingest.go#L175-L193)), adding the `resource_id` it got from the key. So one sample = **17 rows**, all with the same time:

```
time                 resource_id  name           device  value
13:18:59.127         f1a5dc4c…    cpu.usage_pct           0.334
13:18:59.127         f1a5dc4c…    disk.used_pct  /       22.622
13:18:59.127         f1a5dc4c…    disk.used_pct  /boot    5.230
… 14 more
```

4 samples a minute × 17 = 68 rows a minute, about 98 000 a day for this one server.

### Step 4: every minute, job 1001 makes the 1-minute row (`metric_points_1m`)

It takes all raw rows of **one server + one metric + one device + one clock-minute** and stores **average, min and max**. Real CPU minute 10:45 (while `yes` was started):

```
raw metric_points                       metric_points_1m
10:45:14   0.27                         bucket 10:45
10:45:29  41.08    ── job 1001 ──▶       avg 35.49   (0.27+41.08+50.28+50.33)/4
10:45:44  50.28                          min  0.27
10:45:59  50.33                          max 50.33
```

4 rows became 1. Definition: [20261203090100_metric_aggregates.sql:8-18](backend/core/migrations/20261203090100_metric_aggregates.sql#L8-L18). The job runs every minute and re-checks the last hour (`start_offset 1 hour`, `end_offset 1 minute`); a minute is only "finished" once it is 1 minute in the past.

### Step 5: every 30 min, job 1002 makes the 1-hour row (`metric_points_1h`)

Same idea, one row per **clock-hour**, also built from the **raw** rows (not from the 1-minute rows). Real CPU:

```
bucket  avg    min   max
09:00   0.28   0.00  25.85
10:00  13.43   0.03  53.30   ← 227 raw rows became this 1 row
11:00   6.76   0.23  50.47
12:00   3.67   0.20  50.38
```

(227, not 240: a few 15 s readings are missing at 10:16 and 10:48–10:49, when the agent was restarted and re-enrolled.)
An hour is written for good only after it is 1 hour in the past (`end_offset 1 hour`); until then the chart still sees it, computed live from raw (`materialized_only = false`).

### Step 6: the chart picks a table ([metrics_query.go:23-40](backend/core/internal/api/metrics_query.go#L23-L40))

| Chart button | Range     | Table read            |
| ------------ | --------- | --------------------- |
| 1h           | ≤ 6 h    | raw `metric_points` |
| 24h          | ≤ 7 days | `metric_points_1m`  |
| 7d / 30d     | longer    | `metric_points_1h`  |

Charts are capped at about 300 points, so the API groups again if needed (e.g. 24 h of 1-minute rows = 1 440 → grouped into 5-minute points).

### Step 7: old rows are deleted (once a day)

| Job  | Table                 | Deletes rows older than |
| ---- | --------------------- | ----------------------- |
| 1000 | raw `metric_points` | 7 days                  |
| 1003 | `metric_points_1m`  | 90 days                 |
| 1004 | `metric_points_1h`  | 365 days                |

Deletion is by whole **day boxes** (chunks), not row by row. First real deletion to watch: the 2026-12-02 raw box, gone after 2026-12-10 (to-do in [docs/PHASE3.md](docs/PHASE3.md)).

### Try it yourself (pgAdmin)

```sql
SET TIME ZONE 'Asia/Karachi';
-- one minute of raw CPU
SELECT time, value FROM metric_points
WHERE resource_id = 'f1a5dc4c-c86c-4ba1-a817-8428c06338ff' AND name = 'cpu.usage_pct'
  AND time >= '2026-12-07 10:45' AND time < '2026-12-07 10:46' ORDER BY time;
-- the same minute rolled up
SELECT bucket, avg, min, max FROM metric_points_1m
WHERE resource_id = 'f1a5dc4c-c86c-4ba1-a817-8428c06338ff' AND name = 'cpu.usage_pct'
  AND bucket = '2026-12-07 10:45';
-- hours
SELECT bucket, avg, min, max FROM metric_points_1h
WHERE resource_id = 'f1a5dc4c-c86c-4ba1-a817-8428c06338ff' AND name = 'cpu.usage_pct'
ORDER BY bucket DESC LIMIT 6;
```

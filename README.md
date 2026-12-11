# To-Do List — OpenTelemetry Distributed Tracing Demo

A minimal full-stack To-Do application designed specifically to demonstrate **end-to-end distributed tracing** across Go microservices, PostgreSQL, OpenTelemetry Collector Contrib, ClickHouse, and Grafana.

## Architecture

- **React Frontend** (`http://localhost:5173`) — To-Do CRUD UI + latency/error simulation switches + live `Trace ID` display
- **Task Service** (`http://localhost:8081`) — Go microservice handling To-Do CRUD, PostgreSQL `tasks` queries, manual spans, and outgoing HTTP calls to Notification Service
- **Notification Service** (`http://localhost:8082`) — Go microservice simulating notification processing and storing records in PostgreSQL `notifications`
- **PostgreSQL** (`localhost:5432`) — Stores `tasks` and `notifications`
- **OpenTelemetry Collector Contrib** (`4317` gRPC / `4318` HTTP) — Receives OTLP traces, batches them, and exports to ClickHouse
- **ClickHouse** (`8123` HTTP / `9000` TCP) — Stores `otel.otel_traces`
- **Grafana** (`http://localhost:3000`) — Pre-configured with ClickHouse datasource and a starter dashboard

---

## 1. Start Everything with Docker Compose

From the project root:

```bash
docker compose up --build -d
```

Check that all 7 containers are running:

```bash
docker compose ps
```

Open:
- **React To-Do App**: http://localhost:5173
- **Grafana**: http://localhost:3000 (auto-logged in as Admin)

---

## 2. Generate Normal, Slow, and Error Traces

### Option A: Using the React UI (`http://localhost:5173`)
1. Create a task (e.g., `"Buy milk"`) → notice the green **Trace ID** banner at the top.
2. Check **Slow PostgreSQL Query (1.5s)** and create/refresh a task → notice the ~1500 ms response.
3. Check **Slow Notification Service (1.2s)** and create/complete a task → notice the ~1200 ms response.
4. Check **Simulate Notification Service Error** and create a task → notice the HTTP `502` error and **Trace ID**.

### Option B: Using Postman
1. Import [todo-otel-collection.json](postman/todo-otel-collection.json) into Postman.
2. Run requests in **1. Task CRUD (Normal Traces)** and **2. Slow & Error Simulations**.
3. Check the `X-Trace-ID` response header or `trace_id` field in the JSON body.

---

## 3. Investigate Traces in Grafana

1. Open **Grafana** at http://localhost:3000.
2. Go to **Dashboards → OpenTelemetry → To-Do Microservices — Distributed Traces** to immediately see:
   - **Recent Root Traces**
   - **Slow Operations (> 500 ms)** (with SQL queries when `pg_sleep` ran)
   - **Error Spans & Status Messages**
3. Copy any `TraceId` (from the React UI, Postman, or the dashboard) and go to **Explore**:
   - Select the **ClickHouse** datasource.
   - Switch **Query Type** to **Traces** (or search by Trace ID).
   - Paste the `TraceId` and run the query.
4. Inspect the **Trace Waterfall**:
   - You will see **one shared Trace ID** spanning:
     1. `task-service`: `POST /tasks` (incoming HTTP server span)
     2. `task-service`: `task.validate` (manual span)
     3. `task-service`: `task.create` (manual span)
     4. `task-service`: `sql.query` / `INSERT INTO tasks...` (PostgreSQL span)
     5. `task-service`: `HTTP POST` (outgoing HTTP client span injecting `traceparent`)
     6. `notification-service`: `POST /notify` (incoming HTTP span extracting `traceparent`)
     7. `notification-service`: `notification.process` (manual span)
     8. `notification-service`: `sql.query` / `INSERT INTO notifications...` (PostgreSQL span)
   - Click any red error span to expand its **Events / Exception** tab and view the recorded Go error message.

---

## Stop & Clean Up

```bash
docker compose down -v
```


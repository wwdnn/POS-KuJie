# The Kujie server

Run from `apps/server`:

```sh
make -C ../.. run
```

The server listens on `PORT` (default `8080`). `GET /healthz` returns `{"status":"ok"}`. The default store is in-memory. Set `DEV_SEED=1` for sample users and catalog; development accounts `admin` and `cashier` use password `development-only`.

Staff API base path is `/api/v1/staff`. All successful responses use `data` and `meta` (`server_time`, `request_id`); errors use RFC 9457 problem JSON with a machine `code`. Auth uses opaque bearer tokens. Supported actions: `session.open`, `session.stop_orders`, catalog upserts, `table.upsert`, and `menu.set_availability`.

The `postgres` build tag includes the PostgreSQL store and its embedded schema. It is not selected by the default executable yet. See `REPORT.md` for checks and persistence limitations.

# The Kujie server

Go standard-library HTTP server foundation.

```sh
cd apps/server
make -C ../.. run
```

The server listens on `PORT` (default `8080`). `GET /healthz` returns `{"status":"ok"}`.
`STORE_DRIVER=memory` is the supported development store (and the default).
`DATABASE_URL` is read from the environment and reserved for a future persistent store.

Run checks with `make -C ../.. test` and `make -C ../.. lint` from this directory.

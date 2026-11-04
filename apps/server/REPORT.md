# Server foundation verification

Run from `apps/server` on 2026-11-04:

```text
$ go build ./...
(exit 0, no output)
$ go test ./...
?    github.com/thekujie/server/cmd/server             [no test files]
?    github.com/thekujie/server/internal/config        [no test files]
ok   github.com/thekujie/server/internal/httpapi        2.908s
ok   github.com/thekujie/server/internal/store          1.969s
$ go vet ./...
(exit 0, no output)
$ PORT=18080 go run ./cmd/server
server starting address=:18080
$ curl -is http://127.0.0.1:18080/healthz
HTTP/1.1 200 OK
Content-Type: application/json
Content-Length: 16

{"status":"ok"}
```

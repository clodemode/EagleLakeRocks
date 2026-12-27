# Build a static binary, ship it on scratch. No runtime, no package manager,
# nothing to patch — which is the point: this app must survive years of neglect.
FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# CGO off: modernc.org/sqlite is pure Go, so the binary is fully static.
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /eagle-lake-rocks .
# `fly ssh sftp` looks the login user up in /etc/passwd. scratch has none, so
# without this one-line root entry every session is refused. Still no shell.
RUN printf 'root:x:0:0:root:/:/sbin/nologin\n' > /tmp/passwd && printf 'root:x:0:\n' > /tmp/group

FROM scratch
COPY --from=build /eagle-lake-rocks /eagle-lake-rocks
# TLS roots, for outbound HTTPS if it is ever needed.
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /tmp/passwd /tmp/group /etc/
ENV DATA_DIR=/data PORT=8080
EXPOSE 8080
# No USER line: it starts as root to take over the volume, then gives root up
# (giveUpRoot in protection.go).
ENTRYPOINT ["/eagle-lake-rocks"]

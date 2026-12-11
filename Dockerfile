# syntax=docker/dockerfile:1
#
# go.mod / go.sum carry the github.com/jackc/pgx/v5 dependency (production
# Postgres store). It is compiled with `-tags postgres`; without that tag the
# build is the stdlib-only (memory-store) variant.
FROM golang:1.25-alpine AS build
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -tags postgres -trimpath -ldflags="-s -w" \
    -o /out/upgrade-server ./cmd/upgrade-server

FROM alpine:3.20
RUN addgroup -S app && adduser -S -G app app
COPY --from=build /out/upgrade-server /usr/local/bin/upgrade-server

USER app
EXPOSE 8080
ENTRYPOINT ["upgrade-server"]
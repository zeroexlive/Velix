# Velix API (sandbox/testnet only). Multi-stage, non-root runtime.
FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -o /out/velix-api ./cmd/api \
 && CGO_ENABLED=0 go build -trimpath -o /out/velix-migrate ./cmd/migrate \
 && CGO_ENABLED=0 go build -trimpath -o /out/velix-admin ./cmd/admin

FROM alpine:3.22
RUN addgroup -S velix && adduser -S velix -G velix
COPY --from=build /out/velix-api /usr/local/bin/velix-api
COPY --from=build /out/velix-migrate /usr/local/bin/velix-migrate
COPY --from=build /out/velix-admin /usr/local/bin/velix-admin
COPY migrations /migrations
USER velix
EXPOSE 8080
ENTRYPOINT ["velix-api"]

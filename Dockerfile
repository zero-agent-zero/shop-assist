FROM node:24-alpine AS frontend
RUN --mount=type=bind,source=web,target=/input \
    --mount=type=tmpfs,target=/tmp \
    --mount=type=secret,id=build_ca \
    if [ -f /run/secrets/build_ca ]; then export NODE_EXTRA_CA_CERTS=/run/secrets/build_ca; fi; \
    cp -R /input /tmp/web && cd /tmp/web && npm ci --cache /tmp/npm-cache && \
    npm run build && mv app/dist /assets

FROM golang:1.26-alpine AS build
RUN --mount=type=bind,target=/input \
    --mount=type=bind,from=frontend,source=/assets,target=/assets \
    --mount=type=tmpfs,target=/tmp \
    --mount=type=secret,id=build_ca \
    if [ -f /run/secrets/build_ca ]; then export SSL_CERT_FILE=/run/secrets/build_ca; fi; \
    export GOPATH=/tmp/go GOCACHE=/tmp/go-cache CGO_ENABLED=0; \
    mkdir -p /tmp/src/web/app && cd /tmp/src && \
    cp -R /input/cmd /input/internal /input/go.* . && \
    cp /input/web/assets.go web/ && cp -R /assets web/app/dist && \
    go mod download && go build -trimpath -o /shop-assist ./cmd/shop-assist

FROM alpine:3.23
RUN adduser -D -u 10001 shop
COPY --from=build /shop-assist /usr/local/bin/shop-assist
USER 10001:10001
EXPOSE 3000
ENTRYPOINT ["/usr/local/bin/shop-assist"]

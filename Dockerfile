FROM node:22-bookworm-slim AS web
WORKDIR /src
COPY web/package*.json ./
RUN --mount=type=secret,id=build_ca \
    if [ -r /run/secrets/build_ca ]; then export NODE_EXTRA_CA_CERTS=/run/secrets/build_ca; fi && \
    npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build

FROM golang:1.25-bookworm AS api
WORKDIR /src
COPY go.mod ./
COPY api/ ./api/
RUN mkdir -p /out/rootfs/tmp && chmod 1777 /out/rootfs/tmp && \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/vocaltrainer ./api

FROM scratch AS midi
WORKDIR /app
COPY --from=api /out/rootfs/ /
COPY --from=api /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=api /out/vocaltrainer /app/vocaltrainer
COPY --from=web /src/dist /app/web/dist
USER 65532:65532
EXPOSE 3000
ENTRYPOINT ["/app/vocaltrainer"]

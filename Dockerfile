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
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/vocaltrainer ./api

FROM scratch AS midi
WORKDIR /app
COPY --from=api /out/vocaltrainer /app/vocaltrainer
COPY --from=web /src/dist /app/web/dist
USER 65532:65532
EXPOSE 3000
ENTRYPOINT ["/app/vocaltrainer"]

FROM ubuntu:24.04 AS recognizer
ARG TARGETARCH
RUN test "$TARGETARCH" = amd64
ADD --checksum=sha256:f20113aaa33b3149ec8d6a09b2a7963360e65fafd92d69389987a85bbc3ec7a3 https://github.com/Audiveris/audiveris/releases/download/5.11.0/Audiveris-5.11.0-ubuntu24.04-x86_64.deb /tmp/audiveris.deb
ADD --checksum=sha256:daa0c97d651c19fba3b25e81317cd697e9908c8208090c94c3905381c23fc047 https://raw.githubusercontent.com/tesseract-ocr/tessdata/4.1.0/eng.traineddata /tmp/eng.traineddata
RUN dpkg-deb -x /tmp/audiveris.deb /stage

FROM ubuntu:24.04 AS full
RUN apt-get update && apt-get install -y --no-install-recommends \
    libasound2t64 libxext6 libxi6 libxrender1 libxtst6 libfontconfig1 libgomp1 \
    fonts-dejavu-core && rm -rf /var/lib/apt/lists/* && \
    useradd --uid 65532 --user-group --create-home --home-dir /var/lib/vocaltrainer --shell /usr/sbin/nologin vocaltrainer
COPY --from=recognizer /stage/opt/audiveris /opt/audiveris
COPY --from=recognizer --chmod=0444 /tmp/eng.traineddata /opt/tessdata/eng.traineddata
RUN chmod 0755 /opt/tessdata
COPY --from=midi /app /app
ENV AUDIVERIS_BIN=/opt/audiveris/bin/Audiveris \
    TESSDATA_PREFIX=/opt/tessdata \
    GDK_SCALE=1 \
    HOME=/var/lib/vocaltrainer
WORKDIR /app
USER 65532:65532
EXPOSE 3000
ENTRYPOINT ["/app/vocaltrainer"]

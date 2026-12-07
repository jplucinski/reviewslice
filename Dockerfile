# syntax=docker/dockerfile:1

ARG GO_VERSION=1.27.1

FROM golang:${GO_VERSION}-bookworm AS build

ARG VERSION=0.0.0-dev

WORKDIR /src

RUN apt-get update \
    && apt-get install -y --no-install-recommends build-essential \
    && rm -rf /var/lib/apt/lists/*

COPY go.mod go.sum ./
RUN go mod download

COPY . .

ENV CGO_ENABLED=1
RUN go build -trimpath \
    -ldflags "-s -w -X main.releaseVersion=${VERSION} -linkmode=external" \
    -o /out/changegraph ./cmd/changegraph

FROM debian:bookworm-slim

RUN apt-get update \
    && apt-get install -y --no-install-recommends git ca-certificates tzdata \
    && rm -rf /var/lib/apt/lists/* \
    && git config --system safe.directory '*'

COPY --from=build /out/changegraph /usr/local/bin/changegraph

ENV TERM=xterm-256color \
    COLORTERM=truecolor

LABEL org.opencontainers.image.title="changegraph" \
      org.opencontainers.image.description="Local code review for Java/Spring repositories" \
      org.opencontainers.image.source="https://github.com/jedrz/changegraph"

WORKDIR /repo
ENTRYPOINT ["changegraph"]

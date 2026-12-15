# Two images: "standard" has ffmpeg for video thumbnails, "small" has only Koppu.
FROM --platform=$BUILDPLATFORM node:26-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --ignore-scripts
COPY web .
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/dist web/dist
ARG TARGETOS TARGETARCH VERSION=dev
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w -X main.version=$VERSION" -o /out/koppu ./cmd/koppu && mkdir /out/data

FROM scratch AS small
COPY --from=build /out/koppu /koppu
COPY --from=build --chown=1000:1000 /out/data /data
ENV KOPPU_DATA=/data KOPPU_LISTEN=:8080 KOPPU_FOLDERS=Files=/files
USER 1000:1000
VOLUME /data
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=3s CMD ["/koppu", "health"]
ENTRYPOINT ["/koppu"]

FROM alpine:3.23 AS standard
RUN apk add --no-cache ffmpeg
COPY --from=small / /
ENV KOPPU_DATA=/data KOPPU_LISTEN=:8080 KOPPU_FOLDERS=Files=/files
USER 1000:1000
VOLUME /data
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=3s CMD ["/koppu", "health"]
ENTRYPOINT ["/koppu"]

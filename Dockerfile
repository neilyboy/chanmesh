FROM node:22-alpine AS web
WORKDIR /app/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM golang:1.24-alpine AS build
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./
COPY --from=web /app/web/dist ./web/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/chanmesh .

FROM alpine:3.22
RUN apk add --no-cache ca-certificates ffmpeg && adduser -D -u 10001 chanmesh && mkdir /data && chown chanmesh /data
RUN mkdir /exchange && chown 10001:10001 /exchange && chmod 700 /exchange
USER chanmesh
COPY --from=build /out/chanmesh /usr/local/bin/chanmesh
EXPOSE 8080
VOLUME ["/data"]
ENTRYPOINT ["chanmesh", "-listen", "0.0.0.0:8080", "-data", "/data"]

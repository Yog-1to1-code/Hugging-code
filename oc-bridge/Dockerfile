# syntax=docker/dockerfile:1

# ---- build stage ----
FROM golang:1.22-alpine AS build
WORKDIR /src
# no external modules; stdlib only
COPY go.mod ./
COPY *.go ./
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/oc-bridge .

# ---- runtime stage ----
FROM alpine:3.20
RUN apk add --no-cache ca-certificates && adduser -D -u 10001 bridge
WORKDIR /app
COPY --from=build /out/oc-bridge /app/oc-bridge
COPY profile.example.json /app/profile.example.json
ENV PORT=8080 \
    PROFILE_PATH=/app/profile.example.json
USER bridge
EXPOSE 8080
ENTRYPOINT ["/app/oc-bridge"]

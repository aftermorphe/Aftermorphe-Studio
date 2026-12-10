# Build a static Go binary, then ship it on a minimal distroless image (~12 MB, no shell).
FROM golang:1.24-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/server /server
# Listens on $PORT (Cloud Run, Render) or :8080 by default.
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/server"]

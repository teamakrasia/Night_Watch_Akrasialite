# syntax=docker/dockerfile:1

# Build
FROM golang:1.26-alpine AS build
WORKDIR /src
ENV CGO_ENABLED=0
COPY go.mod ./
COPY . .
RUN go build -trimpath -ldflags "-s -w" -o /out/nightwatch .

# Run: distroless static, unprivileged. No shell, no package manager, no deps.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/nightwatch /nightwatch
ENV PORT=8080
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/nightwatch"]

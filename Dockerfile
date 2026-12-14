# syntax=docker/dockerfile:1
# Epic Online Services for the Switch titles that use it. Plain HTTP inside the pod network:
# Traefik terminates the console's TLS for api.epicgames.dev and forwards the stream, the same
# arrangement as platforms/switch/games/klei and servers/t17.
FROM --platform=$BUILDPLATFORM golang:1.26-alpine@sha256:d8fb4fff81351d1107e8cf6e1e542e556dcb78bb55e70631c65813e4a4e685dd AS build
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY go.mod ./
COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -buildvcs=false -ldflags="-s -w" -o /out/eosd ./cmd/eosd

FROM gcr.io/distroless/static@sha256:4c2cd1dee442c9a99924a378c7c126fac8fef14771579ef567c3f2bdd7a5122a
COPY --from=build /out/eosd /eosd
USER nonroot:nonroot
EXPOSE 22620 22621
ENTRYPOINT ["/eosd"]

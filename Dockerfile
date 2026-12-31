# The build stages run on the machine's own platform and cross-compile, which is
# much faster than emulating the other one.
FROM --platform=$BUILDPLATFORM node:24-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
COPY web/projects/core/package.json projects/core/
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS server
WORKDIR /src/go
ENV GOWORK=off CGO_ENABLED=0
# Dependencies change less often than code, so they get a layer of their own.
COPY go/core/go.mod core/
COPY go/adapters/httpapi/go.mod go/adapters/httpapi/go.sum adapters/httpapi/
COPY go/adapters/kube/go.mod go/adapters/kube/go.sum adapters/kube/
COPY go/adapters/oidc/go.mod go/adapters/oidc/go.sum adapters/oidc/
COPY go/adapters/postgres/go.mod go/adapters/postgres/go.sum adapters/postgres/
COPY go/cmd/podstory/go.mod go/cmd/podstory/go.sum cmd/podstory/
RUN cd cmd/podstory && go mod download
COPY go/ ./
ARG TARGETOS TARGETARCH
RUN cd cmd/podstory && GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /podstory .

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=server /podstory /podstory
COPY --from=web /src/web/dist/app/browser /web
ENV PODSTORY_ADDRESS=0.0.0.0:8080 PODSTORY_WEB_DIR=/web
EXPOSE 8080
ENTRYPOINT ["/podstory"]

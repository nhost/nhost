FROM golang:1.27.4-alpine3.24 AS build

RUN apk add --no-cache build-base pkgconf vips-dev
WORKDIR /src

COPY go.mod go.sum ./
COPY vendor/ vendor/
COPY internal/lib/ internal/lib/
COPY services/auth/ services/auth/
COPY services/storage/ services/storage/
COPY services/constellation/ services/constellation/
COPY services/engine/ services/engine/

ARG VERSION=dev
RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=1 GOEXPERIMENT=jsonv2 go build -mod=vendor -trimpath \
    -ldflags "-s -w -X main.Version=${VERSION} -X github.com/nhost/nhost/services/storage/controller.buildVersion=${VERSION}" \
    -o /out/nhost-engine ./services/engine

FROM alpine:3.24

# libheif uses aom for AVIF and GPL-licensed x265 for HEIC in this example image.
RUN apk add --no-cache ca-certificates vips vips-heif libheif-aom libheif-x265 \
    && addgroup -S engine && adduser -S -G engine engine
COPY --from=build /out/nhost-engine /usr/local/bin/nhost-engine

USER engine
ENTRYPOINT ["nhost-engine"]
CMD ["serve"]

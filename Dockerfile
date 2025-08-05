FROM golang:1.24.5 AS build

WORKDIR /src
COPY . /src/
RUN CGO_ENABLED=0 go build -ldflags="-s -w"

FROM registry.deckhouse.io/base_images/distroless:latest
COPY --from=build /src/yandex-preempt-healer /yandex-preempt-healer
ENTRYPOINT [ "/yandex-preempt-healer" ]

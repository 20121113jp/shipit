FROM golang:1.20-alpine AS build
RUN apk add --no-cache git
WORKDIR /src
COPY . .
RUN go build -o /out/shipit ./cmd/shipit

FROM alpine:3.18
RUN apk add --no-cache ca-certificates git bash
COPY --from=build /out/shipit /usr/local/bin/shipit
ENTRYPOINT ["/usr/local/bin/shipit"]

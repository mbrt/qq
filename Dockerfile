FROM golang:1.26-trixie AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd cmd
COPY internal internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /qq ./cmd/qq

FROM gcr.io/distroless/static-debian13:nonroot
COPY --from=build /qq /qq
USER 1000:1000
EXPOSE 8080
ENTRYPOINT ["/qq"]
CMD ["serve", "--no-browser", "--config", "/etc/qq/config.yaml"]

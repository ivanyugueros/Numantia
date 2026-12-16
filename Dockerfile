FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=secret,id=build_ca if [ -f /run/secrets/build_ca ]; then export SSL_CERT_FILE=/run/secrets/build_ca; fi; go mod download
COPY *.go defaults.json ./
COPY sdk/ sdk/
COPY policies/ policies/
COPY schemas/ schemas/
COPY ui/ ui/
COPY integrations/github.yml integrations/
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -o /runner . && mkdir /data

FROM scratch
COPY LICENSE /LICENSE
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build --chown=65532:65532 /data /data
COPY --from=build /runner /runner
ENV LISTEN=:3000 STATE_FILE=/data/state.json
USER 65532:65532
EXPOSE 3000
ENTRYPOINT ["/runner"]
CMD ["serve"]
LABEL org.opencontainers.image.title="Keep It Safe" \
      org.opencontainers.image.description="Self-hosted GitHub pull request reviews and embedded OPA policies" \
      org.opencontainers.image.licenses="MIT"

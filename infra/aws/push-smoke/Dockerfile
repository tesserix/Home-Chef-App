FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
COPY rds-global-bundle.pem /app/certs/rds-global-bundle.pem
COPY push-smoke /app/push-smoke
ENTRYPOINT ["/app/push-smoke"]

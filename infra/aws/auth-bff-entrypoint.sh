#!/bin/sh
set -eu
umask 077
printf '%s' "$PRODUCTS_CONFIG_JSON" > /tmp/products.json
exec /app/auth-bff

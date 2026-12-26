#!/usr/bin/env bash
set -euo pipefail
# Apply only the preparation-time and weekly ordering changes to revision 20.
base=ba0826bf79b097cae64dbd1303ecc741dd263858
git fetch --no-tags --depth=1 origin "$base"
git diff "$base" HEAD -- apps/api/handlers/{orders,menu,chefs,chef_order_cancel,group_order,menu_review_price_test,order_prep_time_test,weekly_reservation_test}.go apps/api/models/{menu,order}.go apps/api/services/{capacity_slot_test,test_sync_classification,stale_order_cron,unaccepted_order_cron}.go > "$RUNNER_TEMP/weekly.patch"
git restore --source="$base" --staged --worktree apps/api
bash infra/aws/production/kitchen-release/prepare.sh
git apply "$RUNNER_TEMP/weekly.patch"
# Revision 20 predates the shared ReleaseOrderCapacity helper. The
# capacity module is otherwise identical. Keep the existing refund handlers.
git diff --exit-code b1ec91b7472a00687181eb1956c0d3249aa11edb -- apps/api/services/capacity.go
git restore --source=HEAD --worktree apps/api/services/capacity.go
sed -i 's/services.CapacityDay(order.CreatedAt, services.OrderLocation(\&order))/services.ReservedDay(\&order)/' apps/api/handlers/payment.go
sed -i 's/CapacityDay(order.CreatedAt, OrderLocation(\&order))/ReservedDay(\&order)/' apps/api/services/temporal_payment.go
git diff --exit-code HEAD -- apps/api/models/menu.go apps/api/models/order.go

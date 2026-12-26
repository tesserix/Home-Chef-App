#!/usr/bin/env bash
set -euo pipefail
# Apply only the preparation-time and weekly ordering changes to revision 20.
base=ba0826bf79b097cae64dbd1303ecc741dd263858
git fetch --no-tags --depth=1 origin "$base"
git diff "$base" HEAD -- apps/api/handlers/{orders,menu,chefs,chef_order_cancel,group_order,menu_review_price_test,order_prep_time_test,weekly_menu_test}.go apps/api/models/{menu,order}.go apps/api/services/{capacity,capacity_slot_test,test_sync_classification,stale_order_cron,unaccepted_order_cron}.go > "$RUNNER_TEMP/weekly.patch"
git restore --source="$base" --staged --worktree apps/api
bash infra/aws/production/kitchen-release/prepare.sh
git apply "$RUNNER_TEMP/weekly.patch"
git diff --exit-code "$base" -- apps/api/models/menu.go apps/api/models/order.go >/dev/null && exit 1
git diff --exit-code HEAD -- apps/api/models/menu.go apps/api/models/order.go

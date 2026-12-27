select(.family == "fe3dr-production" and .revision == 29 and
  ([.containerDefinitions[] | select(.name == "api") | .secrets[] | select(.name == "STRIPE_AU_TEST_SECRET_KEY") | .valueFrom] |
    length == 1 and (.[0] | startswith("arn:aws:secretsmanager:ap-south-1:838547582458:secret:/fe3dr/production/runtime-") and endswith(":stripe_au_test_secret_key::"))) and
  .taskRoleArn == "arn:aws:iam::838547582458:role/fe3dr-production-runtime" and
  ([.containerDefinitions[] | select(.name == "api") | .image] == [$old]) and
  ([.containerDefinitions[] | select(.name == "api") | .environment[] |
    select(.name == "FE3DR_PRIVATE_OCR") | .value] == ["enabled"]))
| del(.taskDefinitionArn,.revision,.status,.requiresAttributes,.compatibilities,.registeredAt,.registeredBy,.deregisteredAt)
| (.containerDefinitions[] | select(.name == "api") | .image) = $image

| select(([.containerDefinitions[] | select(.name == "api")] | length) == 1)
| select(([.containerDefinitions[] | select(.name=="api") | (.environment + .secrets)[] |
    select(.name | endswith("_DIRECT_CHARGES"))] | sort_by(.name)) ==
    [{"name":"STRIPE_AU_TEST_DIRECT_CHARGES","value":"true"},{"name":"STRIPE_NZ_TEST_DIRECT_CHARGES","value":"true"}])
| select(all(.containerDefinitions[] | (.environment + .secrets)[]?; .name != "STRIPE_VAULT_KEY" and .name != "STRIPE_OWNER_SETUP"))
| (.containerDefinitions[] | select(.name=="api")) as $api
| select([$api.environment[] | select(.name=="STRIPE_AU_PILOT_KITCHEN") | .value] == ["2bf166b6-9eff-4eca-aae5-e69f476f07f2"])
| select([$api.environment[] | select(.name=="STRIPE_KITCHEN_COUNTRY") | .value] == ["AU"])
| ($api.secrets[] | select(.name=="STRIPE_AU_TEST_SECRET_KEY") | .valueFrom | rtrimstr(":stripe_au_test_secret_key::")) as $runtime
| select(([$api.secrets[] | select(.name | startswith("STRIPE_KITCHEN_"))] | sort_by(.name)) ==
    ({"ID":"chef","ACCOUNT":"account","SECRET":"secret","PUBLIC":"public","WEBHOOK":"webhook"}
      | to_entries | map({name:("STRIPE_KITCHEN_" + .key),valueFrom:($runtime + ":kitchen_stripe_" + .value + "::")}) | sort_by(.name)))
| (.containerDefinitions[] | select(.name=="api")) |= (
    .environment += [{"name":"STRIPE_OWNER_SETUP","value":"true"}]
    | .secrets += [{"name":"STRIPE_VAULT_KEY","valueFrom":($runtime + ":stripe_owner_vault_key::")}]
  )

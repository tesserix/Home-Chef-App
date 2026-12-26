select(.family == "fe3dr-production" and .revision == 23 and $enabled and
  ([.containerDefinitions[] | select(.name == "api") | .secrets[] | select(.name == "STRIPE_AU_TEST_SECRET_KEY") | .valueFrom] |
    length == 1 and (.[0] | startswith("arn:aws:secretsmanager:ap-south-1:838547582458:secret:/fe3dr/production/runtime-") and endswith(":stripe_au_test_secret_key::"))) and
  .taskRoleArn == "arn:aws:iam::838547582458:role/fe3dr-production-runtime" and
  ([.containerDefinitions[] | select(.name == "api") | .image] == [$old]) and
  ([.containerDefinitions[] | select(.name == "api") | .environment[] |
    select(.name == "FE3DR_PRIVATE_OCR") | .value] == ["enabled"]))
| del(.taskDefinitionArn,.revision,.status,.requiresAttributes,.compatibilities,.registeredAt,.registeredBy,.deregisteredAt)
| (.containerDefinitions[] | select(.name == "api") | .image) = $image

| select(([.containerDefinitions[] | select(.name == "api")] | length) == 1)

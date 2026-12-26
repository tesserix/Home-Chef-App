select(.family == "fe3dr-production" and .revision == 21 and
  .taskRoleArn == "arn:aws:iam::838547582458:role/fe3dr-production-runtime" and
  ([.containerDefinitions[] | select(.name == "api") | .image] == [$old]) and
  ([.containerDefinitions[] | select(.name == "api") | .environment[] |
    select(.name == "FE3DR_PRIVATE_OCR") | .value] == ["enabled"]))
| del(.taskDefinitionArn,.revision,.status,.requiresAttributes,.compatibilities,.registeredAt,.registeredBy,.deregisteredAt)
| (.containerDefinitions[] | select(.name == "api") | .image) = $image

| if $enabled then
    (.containerDefinitions[] | select(.name == "api")) |= (
      [.secrets[] | select(.name == "DB_PASSWORD") | .valueFrom | split(":db_password:")[0]] as $runtime
      | select(($runtime | length) == 1 and ($runtime[0] | startswith("arn:aws:secretsmanager:ap-south-1:838547582458:secret:/fe3dr/production/runtime-")))
      | .secrets += [{name:"STRIPE_AU_TEST_SECRET_KEY",valueFrom:($runtime[0]+":stripe_au_test_secret_key::")}]
    )
  else . end
| select(([.containerDefinitions[] | select(.name == "api")] | length) == 1)

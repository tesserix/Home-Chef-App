select(.family == "fe3dr-production" and .revision == 17 and
  .taskRoleArn == "arn:aws:iam::838547582458:role/fe3dr-production-runtime" and
  ([.containerDefinitions[] | select(.name == "api") | .image] == [$old]))
| del(.taskDefinitionArn,.revision,.status,.requiresAttributes,.compatibilities,.registeredAt,.registeredBy,.deregisteredAt)
| (.containerDefinitions[] | select(.name == "api")) |= (
    .image = $image |
    .environment = ([.environment[] | select(.name != "FE3DR_PRIVATE_OCR")] +
      [{"name":"FE3DR_PRIVATE_OCR","value":"enabled"}])
  )

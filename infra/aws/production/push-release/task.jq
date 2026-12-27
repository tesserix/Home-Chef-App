select(.family == "fe3dr-production" and .revision == 32 and
  .taskRoleArn == "arn:aws:iam::838547582458:role/fe3dr-production-runtime" and
  .executionRoleArn == "arn:aws:iam::838547582458:role/fe3dr-production-execution" and
  [.containerDefinitions[] | select(.name=="api") | .image] == [$old])
| del(.taskDefinitionArn,.revision,.status,.requiresAttributes,.compatibilities,.registeredAt,.registeredBy,.deregisteredAt)
| (.containerDefinitions[] | select(.name=="api")) |= (
    .image = $image
    | .secrets += [{name:"PUSH_VAULT_KEY",valueFrom:"arn:aws:secretsmanager:ap-south-1:838547582458:secret:/fe3dr/production/push-vault-87nH3u"}]
    | if $phase == "bootstrap" then
        .environment += [{name:"PUSH_VALIDATE_SENDER",value:"true"}]
        | .secrets += [{name:"FCM_SERVICE_ACCOUNT_JSON",valueFrom:"arn:aws:secretsmanager:ap-south-1:838547582458:secret:/fe3dr/production/fcm-sender-aeYo16"}]
      else . end)

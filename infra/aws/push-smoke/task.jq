select(.family == "fe3dr-production" and
  .executionRoleArn == "arn:aws:iam::838547582458:role/fe3dr-production-execution" and
  .runtimePlatform.cpuArchitecture == "ARM64")
| {
    family: "fe3dr-push-smoke", executionRoleArn, runtimePlatform,
    cpu: "256", memory: "512", requiresCompatibilities: ["FARGATE"], networkMode: "awsvpc",
    containerDefinitions: [
      .containerDefinitions[] | select(.name == "api") |
      {
        name: "push-smoke", image: $image, essential: true, readonlyRootFilesystem: true,
        environment: [.environment[] | select(.name | IN("ENVIRONMENT","DB_HOST","DB_PORT","DB_NAME","DB_USER","PGSSLROOTCERT"))],
        secrets: [.secrets[] | select(.name | IN("DB_PASSWORD","PUSH_VAULT_KEY"))]
      }
    ]
  }
| select((.containerDefinitions | length) == 1 and
         (.containerDefinitions[0].environment | length) == 6 and
         (.containerDefinitions[0].secrets | length) == 2)

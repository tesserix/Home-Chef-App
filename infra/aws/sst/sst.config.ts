/// <reference path="./.sst/platform/config.d.ts" />

export default $config({
  async app(input) {
    const { execFileSync } = await import("node:child_process");
    const { deployment } = await import("./config.mjs");
    const account = execFileSync("aws", ["sts", "get-caller-identity", "--query", "Account", "--output", "text", "--region", "ap-south-1"], { encoding: "utf8" }).trim();
    const target = deployment(input.stage, account);
    return {
      name: "fe3dr",
      home: "aws",
      removal: "retain",
      protect: true,
      providers: { aws: { version: "7.20.0", region: "ap-south-1", allowedAccountIds: [target.account] } },
    };
  },
  async run() {
    const { deployment } = await import("./config.mjs");
    const { accountId } = await aws.getCallerIdentity({});
    const target = deployment($app.stage, accountId);
    const [api, auth, db, role, service, pools] = await Promise.all([
      aws.ecr.getRepository({ name: target.repo + "/api" }),
      aws.ecr.getRepository({ name: target.repo + "/auth-bff" }),
      aws.rds.getInstance({ dbInstanceIdentifier: target.database }),
      aws.iam.getRole({ name: target.role }),
      aws.ecs.getService({
        clusterArn: `arn:aws:ecs:ap-south-1:${accountId}:cluster/${target.service}`,
        serviceName: target.service,
      }),
      aws.cognito.getUserPools({ name: target.pool }),
    ]);
    if (pools.ids.length !== 1) throw new Error("Expected one Fe3dr Cognito pool");
    let portalService, portals, versionFunction;
    if ($app.stage === "production") {
      const { webRelease } = await import("./config.mjs");
      const { sites } = await import("./sites/service");
      const release = webRelease($app.stage, "sha256:a6e9f2ec28a29e03a0debdd3f2af9d8171ac36669f698c67582b471e9cac66a6");
      portalService = await sites(accountId, release.digest, release.hosts, release.standbyCount);
      const { cdn } = await import("./sites/cdn");
      portals = await cdn(accountId, release.hosts);
      const { versionApi } = await import("./version");
      versionFunction = await versionApi(release.hosts, true);
    }
    return { versionFunction, portals, portalService, userPoolId: pools.ids[0], taskDefinition: service.taskDefinition, apiRepository: api.repositoryUrl, authRepository: auth.repositoryUrl, vpcSecurityGroups: db.vpcSecurityGroups, deployRole: role.arn };
  },
});

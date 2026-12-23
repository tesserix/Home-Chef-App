const stages = {
  production: { account: '838547582458', repo: 'fe3dr-production', service: 'fe3dr-production', pool: 'fe3dr-production-users', database: 'prod-postgres', role: 'fe3dr-production-deploy' },
  development: { account: '737498657979', repo: 'homechef-development', service: 'homechef-development', pool: 'homechef-development-access', database: 'development-shared-postgres', role: 'fe3dr-dev-deploy' },
};

export function deployment(stage, account) {
  if (!Object.hasOwn(stages, stage) || stages[stage].account !== account) {
    throw new Error('Fe3dr requires an explicit stage and matching AWS account');
  }
  return stages[stage];
}

export function webRelease(stage, digest) {
  if(stage !== 'production' || !/^sha256:[a-f0-9]{64}$/.test(digest)) throw new Error('Expected an immutable production web digest');
  return {digest, standbyCount:0, hosts:['fe3dr.com','vendors.fe3dr.com','delivery.fe3dr.com']};
}

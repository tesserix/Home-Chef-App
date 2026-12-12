// Preview binaries use immutable source identities; store builds retain their configured policy.
function withPreviewRuntime(config,environment=process.env){
 if(environment.HOMECHEF_PREVIEW_BUILD!=='1')return config;
 const local=environment.GITHUB_SHA;
 const cloud=environment.EAS_BUILD_GIT_COMMIT_HASH;
 if(local&&cloud&&local!==cloud)throw new Error('Preview build commit identities do not match.');
 const commit=cloud||local;
 if(!commit||!(/^[a-f0-9]{40}$/).test(commit))throw new Error('Preview builds require a valid GitHub or EAS commit identity.');
 return {...config,runtimeVersion:'preview-'+commit};
}
module.exports={withPreviewRuntime};

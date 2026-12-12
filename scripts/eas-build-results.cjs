const fs=require('node:fs');
const {execFileSync}=require('node:child_process');

function assertFinishedBuild(build,platform,commit){
 if(build.status!=='FINISHED')throw new Error('Native build must be FINISHED before verification succeeds.');
 if(build.platform!==platform.toUpperCase())throw new Error('Native build platform does not match the request.');
 if(build.gitCommitHash!==commit)throw new Error('Native build source does not match the requested commit.');
 if(!build.artifacts?.buildUrl||!build.artifacts.buildUrl.startsWith('https://'))throw new Error('Native build has no downloadable artifact.');
}
module.exports={assertFinishedBuild};

if(require.main===module){
 try{
  const builds=JSON.parse(fs.readFileSync(process.argv[2],'utf8'));
  const platforms=process.argv[3]==='all'?['IOS','ANDROID']:[process.argv[3].toUpperCase()];
  if(!Array.isArray(builds)||builds.length!==platforms.length)throw new Error('Native build results do not cover the requested platforms.');
  const seen=new Set();
  for(const item of builds){
   if(!/^[a-f0-9-]{36}$/.test(item.id))throw new Error('Invalid native build identity.');
   const build=JSON.parse(execFileSync('eas',['build:view',item.id,'--json'],{encoding:'utf8',stdio:['ignore','pipe','inherit']}));
   if(!platforms.includes(build.platform)||seen.has(build.platform))throw new Error('Unexpected or duplicate native build platform.');
   assertFinishedBuild(build,build.platform,process.env.GITHUB_SHA);
   seen.add(build.platform);
   console.log(`Verified ${build.platform} build ${build.id}: FINISHED with an artifact.`);
  }
 }catch(error){console.error(error.message);process.exitCode=1}
}

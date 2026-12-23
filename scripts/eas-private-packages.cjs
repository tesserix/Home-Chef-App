const fs=require('node:fs');
const os=require('node:os');
const path=require('node:path');

function configurePrivatePackages(token,destination=path.join(os.homedir(),'.npmrc')){
 if(typeof token!=='string'||!token||/[\r\n]/.test(token))throw new Error('A valid private-package read token must be configured for this EAS environment.');
 fs.appendFileSync(destination,`//npm.pkg.github.com/:_authToken=${token}\n`,{mode:0o600});
 fs.chmodSync(destination,0o600);
}
module.exports={configurePrivatePackages};
if(require.main===module){
 try{configurePrivatePackages(process.env.HOMECHEF_GITHUB_PACKAGES_TOKEN||process.env.NODE_AUTH_TOKEN,process.env.NPM_CONFIG_USERCONFIG)}
 catch(error){console.error(error.message);process.exitCode=1}
}

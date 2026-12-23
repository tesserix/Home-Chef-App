const {test}=require('node:test');
const assert=require('node:assert/strict');
const fs=require('node:fs');
const os=require('node:os');
const path=require('node:path');
const {configurePrivatePackages}=require('./eas-private-packages.cjs');

test('adds registry access without replacing existing npm settings',t=>{
 const directory=fs.mkdtempSync(path.join(os.tmpdir(),'homechef-eas-test-'));
 t.after(()=>fs.rmSync(directory,{recursive:true,force:true}));
 const destination=path.join(directory,'.npmrc');
 fs.writeFileSync(destination,'fund=false\n');
 configurePrivatePackages('fixture_package_read_token',destination);
 assert.equal(fs.readFileSync(destination,'utf8'),'fund=false\n//npm.pkg.github.com/:_authToken=fixture_package_read_token\n');
 assert.equal(fs.statSync(destination).mode & 0o777,0o600);
});
test('rejects missing tokens and npm configuration injection before writing',t=>{
 const directory=fs.mkdtempSync(path.join(os.tmpdir(),'homechef-eas-test-'));
 t.after(()=>fs.rmSync(directory,{recursive:true,force:true}));
 const destination=path.join(directory,'.npmrc');
 for(const token of ['',undefined,'token\nregistry=invalid','token\r'])assert.throws(()=>configurePrivatePackages(token,destination));
 assert.equal(fs.existsSync(destination),false);
});
test('uses an isolated user config when supplied by the local builder',t=>{
 const directory=fs.mkdtempSync(path.join(os.tmpdir(),'homechef-eas-test-'));
 t.after(()=>fs.rmSync(directory,{recursive:true,force:true}));
 const destination=path.join(directory,'builder.npmrc');
 const {status}=require('node:child_process').spawnSync(process.execPath,[require.resolve('./eas-private-packages.cjs')],{
   env:{HOME:directory,NPM_CONFIG_USERCONFIG:destination,NODE_AUTH_TOKEN:'fixture_package_read_token'}
 });
 assert.equal(status,0);
 assert.equal(fs.existsSync(path.join(directory,'.npmrc')),false);
 assert.equal(fs.statSync(destination).mode & 0o777,0o600);
});

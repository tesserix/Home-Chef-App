import { sign } from 'node:crypto';
import { pathToFileURL } from 'node:url';

const target = process.env.TESTFLIGHT_APP || 'vendor';
if (!['customer','vendor'].includes(target)) throw Error('Unexpected app');
const app = target === 'customer' ? '6780689976' : '6780689641';
const bundle = 'com.tesserix.homechef.' + target;
const projectId = target === 'customer' ? '259c48bf-fb51-4f93-8fdc-7149aa15f881' : 'e97eea3f-75ca-4666-9174-eba51ee40eab';
function requireOne(items, label) {
  if (items.length !== 1) throw Error('Expected exactly one ' + label);
  return items[0];
}
export function selectBuild(builds, number) {
  return requireOne(builds.filter(({attributes:a}) =>
    a.version === number && a.processingState === 'VALID' && a.expired === false), 'valid iOS build');
}
export function selectGroups(groups, role = 'vendor') {
  if (role === 'customer') {
    return [true,false].map(internal => requireOne(
      groups.filter(g => g.attributes.isInternalGroup === internal),
      internal ? 'customer internal group' : 'customer external group'));
  }
  if (role !== 'vendor') throw Error('Unexpected app');
  return [
    requireOne(groups.filter(g => g.attributes.isInternalGroup && g.attributes.name === "Internal Testing"), 'internal group'),
    requireOne(groups.filter(({attributes:a}) => a.isInternalGroup === false &&
      a.name === 'Fe3dr Vendor Beta'), 'Fe3dr Vendor Beta group')
  ];
}

// Resolve only the submission identity already assigned to this Expo project.
// Keep signing material in memory and never print API response bodies.
async function appleToken() {
  async function expo(query, variables = {}) {
    const r = await fetch('https://api.expo.dev/graphql', {
      method:'POST', redirect:'error',
      headers:{authorization:'Bearer ' + process.env.EXPO_TOKEN,'content-type':'application/json'},
      body:JSON.stringify({query,variables})
    });
    if (!r.ok) throw Error('Expo lookup failed ' + r.status);
    const result = await r.json();
    if (result.errors) throw Error('Expo lookup failed ' + (result.errors[0]?.extensions?.code || 'query'));
    return result.data;
  }
  const {app:{byFullName:project}} = await expo(`query Project {
    app { byFullName(fullName:"@tesserix-org/homechef-${target}") {
      id iosAppCredentials { appleAppIdentifier { bundleIdentifier }
        appleTeam { appleTeamIdentifier } appStoreConnectApiKeyForSubmissions { id appleTeam { appleTeamIdentifier } } }
    } }
  }`);
  if (project.id !== projectId) throw Error('Unexpected Expo project');
  const matches = project.iosAppCredentials.filter(c =>
    c.appleAppIdentifier?.bundleIdentifier === bundle && (c.appStoreConnectApiKeyForSubmissions?.appleTeam?.appleTeamIdentifier ?? c.appleTeam?.appleTeamIdentifier) === '2CRHRRYBPL' &&
    c.appStoreConnectApiKeyForSubmissions);
  console.log("Project records",project.iosAppCredentials.length,"matching bundle", project.iosAppCredentials.filter(c=>c.appleAppIdentifier?.bundleIdentifier===bundle).length,"matching submission identities",matches.length);
  const id = requireOne([...new Set(matches.map(c=>c.appStoreConnectApiKeyForSubmissions.id))], "submission identity");
  const {appStoreConnectApiKey:{byId:key}} = await expo(`query SubmissionKey($id: ID!) {
    appStoreConnectApiKey { byId(id:$id) { issuerIdentifier keyIdentifier keyP8 } }
  }`,{id});
  const encode = obj => Buffer.from(JSON.stringify(obj)).toString('base64url');
  const now = Math.floor(Date.now()/1000);
  const issuer = key.issuerIdentifier ? {iss:key.issuerIdentifier} : {sub:'user'};
  const unsigned = encode({alg:'ES256',kid:key.keyIdentifier,typ:'JWT'}) + '.' +
    encode({...issuer,iat:now-10,exp:now+300,aud:'appstoreconnect-v1'});
  return unsigned + '.' + sign('sha256',Buffer.from(unsigned),{key:key.keyP8,dsaEncoding:'ieee-p1363'}).toString('base64url');
}

async function main() {
  const number = process.env.BUILD_NUMBER;
  if (process.env.GITHUB_REF !== 'refs/heads/main' || !/^[1-9][0-9]{0,7}$/.test(number)) throw Error('Invalid target');
  const token = await appleToken();
  async function apple(path, data) {
    const r = await fetch('https://api.appstoreconnect.apple.com/v1/' + path,{
      method:data?'POST':'GET', redirect:'error',
      headers:{authorization:'Bearer '+token,'content-type':'application/json'},
      body:data ? JSON.stringify({data}) : undefined
    });
    if (r.status === 204) return;
    const result = await r.json();
    if (!r.ok) throw Error(path.split('?')[0]+' '+r.status+' '+result.errors?.map(e=>e.code).join(','));
    if (result.links?.next) throw Error('Truncated Apple result');
    return result.data;
  }
  if ((await apple('apps/'+app)).attributes.bundleId !== bundle) throw Error('Unexpected Apple app');
  const builds = await apple('builds?filter[app]='+app+'&filter[version]='+number);

  const groups = await apple('apps/'+app+'/betaGroups?limit=200');
  for (const g of groups) console.log(g.attributes.name,g.attributes.isInternalGroup?'internal':'external',g.attributes.publicLinkEnabled===true?'link enabled':'link disabled');
  const build = selectBuild(builds,number);
  const path = 'builds/'+build.id;
  const state = async () => {
    const {attributes:a} = await apple(path+'/buildBetaDetail');
    console.log('Build',number,a.internalBuildState,a.externalBuildState);
    return a.externalBuildState;
  };
  await state();
  const selected = selectGroups(groups,target);
  const pending = await missingGroups(selected,build.id,apple);
  console.log('Missing groups',pending.map(g=>g.attributes.name));
  if (process.env.ASSIGN !== 'true') return;
  for (const group of pending) {
    await apple('betaGroups/'+group.id+'/relationships/builds',[{type:'builds',id:build.id}]);
  }
  if ((await missingGroups(selected,build.id,apple)).length) throw Error('Group membership pending');
  console.log('Verified internal and external group assignment');
  if (await state() === 'READY_FOR_BETA_SUBMISSION') {
    await apple('betaAppReviewSubmissions',{type:'betaAppReviewSubmissions',relationships:{build:{data:{type:'builds',id:build.id}}}});
    await state();
  }
}

if (import.meta.url === pathToFileURL(process.argv[1]).href) {
  main().catch(error => { console.error(error.message); process.exitCode=1; });
}

export async function missingGroups(groups, buildId, apple) {
  const pending = [];
  for (const group of groups) {
    const builds = await apple('betaGroups/'+group.id+'/relationships/builds?limit=200');
    if (!builds.some(candidate => candidate.id === buildId)) pending.push(group);
  }
  return pending;
}

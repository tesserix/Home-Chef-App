const {test}=require('node:test');
const assert=require('node:assert/strict');
const {execFileSync}=require('node:child_process');
const {readFileSync}=require('node:fs');
const {join}=require('node:path');
const root=join(__dirname,'..');
const config={ios:{googleServicesFile:'./GoogleService-Info.plist',bundleIdentifier:'a'},android:{googleServicesFile:'./google-services.json',package:'a'}};

test('takes Firebase config paths from the environment',()=>{
 const {withFirebaseFiles}=require('./expo-firebase-files.cjs');
 const out=withFirebaseFiles(config,{GOOGLE_SERVICES_JSON:'/tmp/a.json',GOOGLE_SERVICE_INFO_PLIST:'/tmp/a.plist'});
 assert.equal(out.android.googleServicesFile,'/tmp/a.json');
 assert.equal(out.ios.googleServicesFile,'/tmp/a.plist');
 assert.equal(out.android.package,'a');
 assert.equal(config.android.googleServicesFile,'./google-services.json');
});
test('keeps the local file paths when the environment is empty',()=>{
 const {withFirebaseFiles}=require('./expo-firebase-files.cjs');
 assert.deepEqual(withFirebaseFiles(config,{}),config);
});
test('every mobile app resolves the Firebase paths',()=>{
 for(const file of ['customer/app.config.ts','vendor/app.config.js','delivery/app.config.js','admin/app.config.js'])
  assert.match(readFileSync(join(root,'apps/mobile-'+file),'utf8'),/withFirebaseFiles\(/,file);
});
test('no Firebase config file is tracked',()=>{
 const tracked=execFileSync('git',['ls-files','*google-services.json','*GoogleService-Info.plist'],{cwd:root,encoding:'utf8'});
 assert.equal(tracked,'');
});
test('the build workflow supplies both files from GitHub secrets',()=>{
 const workflow=readFileSync(join(root,'.github/workflows/homechef-mobile-build.yml'),'utf8');
 for(const name of ['FIREBASE_ANDROID_','FIREBASE_IOS_','GOOGLE_SERVICES_JSON','GOOGLE_SERVICE_INFO_PLIST'])assert.ok(workflow.includes(name),name);
});

test('customer and vendor override only conflicting Firebase notification defaults',()=>{
 const {resolveDefaults}=require('./with-notification-defaults.cjs');
 for(const app of ['customer','vendor']){
  const {expo}=JSON.parse(readFileSync(join(root,'apps/mobile-'+app,'app.json'),'utf8'));
  assert.equal(expo.plugins[0],'../../scripts/with-notification-defaults.cjs');
 }
 const channel={'android:name':'com.google.firebase.messaging.default_notification_channel_id','android:value':'order-updates'};
 const color={'android:name':'com.google.firebase.messaging.default_notification_color','android:resource':'@color/notification_icon_color','tools:replace':'android:label'};
 const other={'android:name':'other','android:value':'other'};
 const entries=[channel,color,other].map($=>({$}));
 resolveDefaults(entries);
 resolveDefaults(entries);
 assert.equal(channel['tools:replace'],'android:value');
 assert.equal(color['tools:replace'],'android:label,android:resource');
 assert.equal(other['tools:replace'],undefined);
});

// Builders supply the untracked Firebase files by path; local runs use the copies beside app.json.
function withFirebaseFiles(config,environment=process.env){
 const android=environment.GOOGLE_SERVICES_JSON;
 const ios=environment.GOOGLE_SERVICE_INFO_PLIST;
 return {
  ...config,
  ...(android&&{android:{...config.android,googleServicesFile:android}}),
  ...(ios&&{ios:{...config.ios,googleServicesFile:ios}}),
 };
}
module.exports={withFirebaseFiles};

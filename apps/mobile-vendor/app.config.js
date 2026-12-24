const {withFirebaseFiles}=require('../../scripts/expo-firebase-files.cjs');
const {withPreviewRuntime}=require('../../scripts/expo-preview-runtime.cjs');
module.exports=({config})=>withPreviewRuntime(withFirebaseFiles(config));

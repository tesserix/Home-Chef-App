// Expo and React Native Firebase both declare these defaults. Keep Expo's
// configured channel and colour without replacing unrelated library metadata.
function resolveDefaults(entries) {
  for (const { $: attrs } of entries) {
    const name = attrs['android:name'];
    const field = name === 'com.google.firebase.messaging.default_notification_channel_id'
      ? 'android:value'
      : name === 'com.google.firebase.messaging.default_notification_color'
        ? 'android:resource'
        : null;
    if (!field || !attrs[field]) continue;
    const existing = (attrs['tools:replace'] || '').split(',').map(s => s.trim()).filter(Boolean);
    attrs['tools:replace'] = [...new Set([...existing, field])].join(',');
  }
}

// Register first so this mod runs after expo-notifications writes its entries.
module.exports = function withNotificationDefaults(config) {
  const { AndroidConfig, withAndroidManifest } = require(
    require.resolve('expo/config-plugins', { paths: [config._internal.projectRoot] })
  );
  return withAndroidManifest(config, mod => {
    const doc = mod.modResults;
    doc.manifest.$['xmlns:tools'] = 'http://schemas.android.com/tools';
    resolveDefaults(AndroidConfig.Manifest.getMainApplicationOrThrow(doc)['meta-data'] || []);
    return mod;
  });
};
module.exports.resolveDefaults = resolveDefaults;

import plist from '@expo/plist';

it('reads iOS configuration using the hardened XML parser', () => {
  const config = plist.parse('<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>Region</key><string>AU/NZ</string></dict></plist>');
  expect(config).toEqual({ Region: 'AU/NZ' });
});

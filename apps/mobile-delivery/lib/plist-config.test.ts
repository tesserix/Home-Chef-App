import plist from '@expo/plist';

it.each(['', '\n', ' \n\t', '\uFEFF'])('reads generated iOS XML with prefix %j', (prefix) => {
  const config = plist.parse(prefix + '<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>Region</key><string>AU/NZ</string></dict></plist>');
  expect(config).toEqual({ Region: 'AU/NZ' });
});

it('rejects XML declarations after non-whitespace content', () => {
  expect(() => plist.parse('<!-- comment --><?xml version="1.0"?><plist version="1.0"><dict/></plist>')).toThrow();
});

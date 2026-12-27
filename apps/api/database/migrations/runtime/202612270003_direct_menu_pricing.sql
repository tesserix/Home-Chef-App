-- Initial configuration only. A zero value disables the adjustment.
INSERT INTO platform_settings (key, value, type)
VALUES ('pricing.direct_menu_adjustment_percent.au_nz', '3.99', 'number')
ON CONFLICT (key) DO NOTHING;

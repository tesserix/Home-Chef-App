INSERT INTO market_timezones (country_code, region_code, region_name, timezone) VALUES
('IN', '', 'India', 'Asia/Kolkata'),
('AU', '', 'Australia', 'Australia/Sydney'),
('NZ', '', 'New Zealand', 'Pacific/Auckland'),
('AU', 'ACT', 'Australian Capital Territory', 'Australia/Sydney'),
('AU', 'NSW', 'New South Wales', 'Australia/Sydney'),
('AU', 'NT', 'Northern Territory', 'Australia/Darwin'),
('AU', 'QLD', 'Queensland', 'Australia/Brisbane'),
('AU', 'SA', 'South Australia', 'Australia/Adelaide'),
('AU', 'TAS', 'Tasmania', 'Australia/Hobart'),
('AU', 'VIC', 'Victoria', 'Australia/Melbourne'),
('AU', 'WA', 'Western Australia', 'Australia/Perth'),
('NZ', 'AUK', 'Auckland', 'Pacific/Auckland'),
('NZ', 'BOP', 'Bay of Plenty', 'Pacific/Auckland'),
('NZ', 'CAN', 'Canterbury', 'Pacific/Auckland'),
('NZ', 'GIS', 'Gisborne', 'Pacific/Auckland'),
('NZ', 'HKB', 'Hawke''s Bay', 'Pacific/Auckland'),
('NZ', 'MBH', 'Marlborough', 'Pacific/Auckland'),
('NZ', 'MWT', 'Manawatū-Whanganui', 'Pacific/Auckland'),
('NZ', 'NSN', 'Nelson', 'Pacific/Auckland'),
('NZ', 'NTL', 'Northland', 'Pacific/Auckland'),
('NZ', 'OTA', 'Otago', 'Pacific/Auckland'),
('NZ', 'STL', 'Southland', 'Pacific/Auckland'),
('NZ', 'TAS', 'Tasman', 'Pacific/Auckland'),
('NZ', 'TKI', 'Taranaki', 'Pacific/Auckland'),
('NZ', 'WGN', 'Wellington', 'Pacific/Auckland'),
('NZ', 'WKO', 'Waikato', 'Pacific/Auckland'),
('NZ', 'WTC', 'West Coast', 'Pacific/Auckland'),
('NZ', 'CIT', 'Chatham Islands', 'Pacific/Chatham')
ON CONFLICT (country_code, region_code) DO NOTHING;

UPDATE chef_profiles SET timezone = COALESCE(
 (SELECT timezone FROM market_timezones WHERE country_code = COALESCE(NULLIF(chef_profiles.payout_country, ''), 'IN')
 AND region_code <> '' AND (lower(region_code) = lower(chef_profiles.state) OR lower(region_name) = lower(chef_profiles.state)) LIMIT 1),
 (SELECT timezone FROM market_timezones WHERE country_code = COALESCE(NULLIF(chef_profiles.payout_country, ''), 'IN') AND region_code = '')
) WHERE timezone IS NULL OR timezone = '';

UPDATE delivery_partners SET timezone = COALESCE(
 (SELECT timezone FROM market_timezones WHERE country_code = COALESCE(NULLIF(delivery_partners.payout_country, ''), 'IN')
 AND region_code <> '' AND (lower(region_code) = lower(delivery_partners.state) OR lower(region_name) = lower(delivery_partners.state)) LIMIT 1),
 (SELECT timezone FROM market_timezones WHERE country_code = COALESCE(NULLIF(delivery_partners.payout_country, ''), 'IN') AND region_code = '')
) WHERE timezone IS NULL OR timezone = '';

INSERT INTO platform_settings (key, value, type) VALUES
('markets.AU.live_enabled', 'false', 'boolean'),
('markets.NZ.live_enabled', 'false', 'boolean')
ON CONFLICT (key) DO NOTHING;

-- Old one-shot transfers have no durable reference: do not automatically replay them.
INSERT INTO platform_settings (key,value,type)
VALUES ('payouts.driver_stripe_cutover_utc',to_char(CURRENT_TIMESTAMP AT TIME ZONE 'UTC','YYYY-MM-DD"T"HH24:MI:SS.US"Z"'),'string')
ON CONFLICT (key) DO NOTHING;

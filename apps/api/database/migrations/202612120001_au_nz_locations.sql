-- Forward-only reference-data expansion. Existing operator edits are retained.

INSERT INTO countries (code, name, native_name, calling_code, currency_code, flag_emoji, region, created_at, updated_at) VALUES
('AU', 'Australia', 'Australia', '+61', 'AUD', '🇦🇺', 'Oceania', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
('NZ', 'New Zealand', 'Aotearoa', '+64', 'NZD', '🇳🇿', 'Oceania', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
ON CONFLICT (code) DO NOTHING;

INSERT INTO states (id, country_code, code, name, type, created_at, updated_at) VALUES
('AU-ACT', 'AU', 'ACT', 'Australian Capital Territory', 'territory', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
('AU-NSW', 'AU', 'NSW', 'New South Wales', 'state', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
('AU-NT', 'AU', 'NT', 'Northern Territory', 'territory', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
('AU-QLD', 'AU', 'QLD', 'Queensland', 'state', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
('AU-SA', 'AU', 'SA', 'South Australia', 'state', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
('AU-TAS', 'AU', 'TAS', 'Tasmania', 'state', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
('AU-VIC', 'AU', 'VIC', 'Victoria', 'state', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
('AU-WA', 'AU', 'WA', 'Western Australia', 'state', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
('NZ-AUK', 'NZ', 'AUK', 'Auckland', 'region', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
('NZ-BOP', 'NZ', 'BOP', 'Bay of Plenty', 'region', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
('NZ-CAN', 'NZ', 'CAN', 'Canterbury', 'region', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
('NZ-GIS', 'NZ', 'GIS', 'Gisborne', 'region', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
('NZ-HKB', 'NZ', 'HKB', 'Hawke''s Bay', 'region', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
('NZ-MBH', 'NZ', 'MBH', 'Marlborough', 'region', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
('NZ-MWT', 'NZ', 'MWT', 'Manawatū-Whanganui', 'region', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
('NZ-NSN', 'NZ', 'NSN', 'Nelson', 'region', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
('NZ-NTL', 'NZ', 'NTL', 'Northland', 'region', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
('NZ-OTA', 'NZ', 'OTA', 'Otago', 'region', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
('NZ-STL', 'NZ', 'STL', 'Southland', 'region', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
('NZ-TAS', 'NZ', 'TAS', 'Tasman', 'region', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
('NZ-TKI', 'NZ', 'TKI', 'Taranaki', 'region', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
('NZ-WGN', 'NZ', 'WGN', 'Wellington', 'region', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
('NZ-WKO', 'NZ', 'WKO', 'Waikato', 'region', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
('NZ-WTC', 'NZ', 'WTC', 'West Coast', 'region', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
('NZ-CIT', 'NZ', 'CIT', 'Chatham Islands', 'territory', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
ON CONFLICT (id) DO NOTHING;

INSERT INTO cities (id, state_id, name, is_major, latitude, longitude, created_at, updated_at) VALUES
('AU-ACT-canberra', 'AU-ACT', 'Canberra', true, -35.28, 149.13, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
('AU-NSW-sydney', 'AU-NSW', 'Sydney', true, -33.87, 151.21, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
('AU-NT-darwin', 'AU-NT', 'Darwin', true, -12.46, 130.84, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
('AU-QLD-brisbane', 'AU-QLD', 'Brisbane', true, -27.47, 153.03, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
('AU-SA-adelaide', 'AU-SA', 'Adelaide', true, -34.93, 138.6, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
('AU-TAS-hobart', 'AU-TAS', 'Hobart', true, -42.88, 147.33, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
('AU-VIC-melbourne', 'AU-VIC', 'Melbourne', true, -37.81, 144.96, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
('AU-WA-perth', 'AU-WA', 'Perth', true, -31.95, 115.86, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
('NZ-AUK-auckland', 'NZ-AUK', 'Auckland', true, -36.85, 174.76, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
('NZ-BOP-tauranga', 'NZ-BOP', 'Tauranga', true, -37.69, 176.17, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
('NZ-CAN-christchurch', 'NZ-CAN', 'Christchurch', true, -43.53, 172.63, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
('NZ-GIS-gisborne', 'NZ-GIS', 'Gisborne', true, -38.66, 178.02, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
('NZ-HKB-napier', 'NZ-HKB', 'Napier', true, -39.49, 176.92, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
('NZ-MBH-blenheim', 'NZ-MBH', 'Blenheim', true, -41.51, 173.95, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
('NZ-MWT-palmerston-north', 'NZ-MWT', 'Palmerston North', true, -40.35, 175.61, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
('NZ-NSN-nelson', 'NZ-NSN', 'Nelson', true, -41.27, 173.28, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
('NZ-NTL-whangārei', 'NZ-NTL', 'Whangārei', true, -35.73, 174.32, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
('NZ-OTA-dunedin', 'NZ-OTA', 'Dunedin', true, -45.87, 170.5, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
('NZ-STL-invercargill', 'NZ-STL', 'Invercargill', true, -46.41, 168.35, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
('NZ-TAS-richmond', 'NZ-TAS', 'Richmond', true, -41.34, 173.19, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
('NZ-TKI-new-plymouth', 'NZ-TKI', 'New Plymouth', true, -39.06, 174.08, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
('NZ-WGN-wellington', 'NZ-WGN', 'Wellington', true, -41.29, 174.78, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
('NZ-WKO-hamilton', 'NZ-WKO', 'Hamilton', true, -37.79, 175.28, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
('NZ-WTC-greymouth', 'NZ-WTC', 'Greymouth', true, -42.45, 171.21, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP),
('NZ-CIT-waitangi', 'NZ-CIT', 'Waitangi', true, -43.95, -176.56, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
ON CONFLICT (id) DO NOTHING;

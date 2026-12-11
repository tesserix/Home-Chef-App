-- Existing currency metadata and active/disabled settings remain operator-owned.
INSERT INTO currencies (id, code, name, symbol, decimal_places, is_active, created_at) VALUES
('dd310a10-64c4-5c7e-9e03-a14bfb30f08e', 'INR', 'Indian Rupee', '₹', 2, true, CURRENT_TIMESTAMP),
('487cbb93-8c1d-5437-a751-ed1032362e39', 'AUD', 'Australian Dollar', 'A$', 2, true, CURRENT_TIMESTAMP),
('9d1864d5-2677-5157-bc5d-a3160f6d886a', 'NZD', 'New Zealand Dollar', 'NZ$', 2, true, CURRENT_TIMESTAMP)
ON CONFLICT (code) DO NOTHING;

-- Initial terms only. Preserve operator edits, including disabled programmes.
-- Existing admin keys are the India programme. Other markets must opt in
-- to fixed referral amounts explicitly in their own currency.
INSERT INTO platform_settings (key, value, type) VALUES
-- Staged offers preserve existing programme behaviour until a market
-- operator supplies a monthly budget and clears staged in the same update.
('chef_monthly_referral.AU', '{"currency":"AUD","staged":true,"enabled":true,"referrerAmount":100,"refereeAmount":50,"milestoneOrders":20,"qualifyingMonths":3,"monthlySpendCap":0}', 'json'),
('chef_monthly_referral.NZ', '{"currency":"NZD","staged":true,"enabled":true,"referrerAmount":100,"refereeAmount":50,"milestoneOrders":20,"qualifyingMonths":3,"monthlySpendCap":0}', 'json'),
('chef_monthly_referral.IN', '{"currency":"INR","staged":true,"enabled":true,"referrerAmount":100,"refereeAmount":50,"milestoneOrders":20,"qualifyingMonths":3,"monthlySpendCap":0}', 'json'),
('chef_rewards.IN', '{"currency":"INR","useLegacySettings":true}', 'json'),
('chef_referral.enabled', 'true', 'boolean'),
('chef_referral.referrer_amount', '500', 'number'),
('chef_referral.referee_amount', '250', 'number'),
('chef_referral.milestone_orders', '10', 'number'),
('chef_referral.monthly_spend_cap', '50000', 'number'),
('chef_loyalty.enabled', 'true', 'boolean'),
('chef_loyalty.earn_rate', '1', 'number'),
('chef_loyalty.redeem_rate', '0.005', 'number'),
('chef_loyalty.min_convert_points', '10000', 'number'),
('chef_loyalty.monthly_convert_cap', '2000', 'number'),
('chef_rewards.AU', '{"currency":"AUD","referral":{"enabled":false},"loyalty":{"enabled":true,"earnRate":1,"redeemRate":0.005,"minConvertPoints":10000,"monthlyConvertCap":2000}}', 'json'),
('chef_rewards.NZ', '{"currency":"NZD","referral":{"enabled":false},"loyalty":{"enabled":true,"earnRate":1,"redeemRate":0.005,"minConvertPoints":10000,"monthlyConvertCap":2000}}', 'json')
ON CONFLICT (key) DO NOTHING;

-- +goose Up
-- Dev seed: the five data centers the frontend mock already shows.
INSERT INTO sites (name, code, city, country, country_code, lat, lng, status) VALUES
    ('New York Data Center',  'DC-1', 'New York',  'United States',        'US', 40.7128,  -74.0060, 'healthy'),
    ('London Data Center',    'DC-2', 'London',    'United Kingdom',       'GB', 51.5074,   -0.1278, 'healthy'),
    ('Dubai Data Center',     'DC-3', 'Dubai',     'United Arab Emirates', 'AE', 25.2048,   55.2708, 'degraded'),
    ('Singapore Data Center', 'DC-4', 'Singapore', 'Singapore',            'SG',  1.3521,  103.8198, 'healthy'),
    ('Sydney Data Center',    'DC-5', 'Sydney',    'Australia',            'AU', -33.8688, 151.2093, 'offline')
ON CONFLICT (code) DO NOTHING;

-- +goose Down
DELETE FROM sites WHERE code IN ('DC-1', 'DC-2', 'DC-3', 'DC-4', 'DC-5');

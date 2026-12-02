-- +goose Up
-- Dev seed: a few servers, network devices and IoT devices under DC-2…DC-5.
-- Rows join on the site code, so a missing or soft-deleted site (e.g. DC-1) is skipped.
-- external_id 'serial:NX-SEED-…' marks seed rows so Down removes exactly these.
-- DC-6 / SH-DC-01 get nothing on purpose (deletable sites for testing the 409 rule).
INSERT INTO resources (site_id, kind, name, hostname, ip, public_ip, vendor, model,
                       environment, tags, status, source, external_id, attributes, last_seen_at)
SELECT s.id, v.kind, v.name, v.hostname, v.ip::inet, v.public_ip::inet, v.vendor, v.model,
       v.environment, v.tags, v.status, v.source, v.external_id, v.attributes::jsonb,
       CASE WHEN v.source = 'manual' THEN NULL ELSE now() - interval '2 minutes' END
FROM (VALUES
    -- DC-2 London
    ('DC-2', 'server',  'web-frontend-01', 'web-01.example.com',   '10.10.1.15', '54.210.12.41', 'Dell',      'PowerEdge R650',   'Production',  ARRAY['web','frontend'],    'online',   'agent',     'serial:NX-SEED-0001', '{"os":"Ubuntu 22.04 LTS","provider":"On-prem","role":"web"}'),
    ('DC-2', 'server',  'test-runner-01',  'runner-01.example.com','10.10.6.10', NULL,           'Dell',      'PowerEdge R450',   'Testing',     ARRAY['ci','testing'],      'online',   'agent',     'serial:NX-SEED-0002', '{"os":"Debian 12","provider":"On-prem","role":"ci"}'),
    ('DC-2', 'network', 'lon-core-sw-01',  '',                     '10.10.0.2',  NULL,           'Cisco',     'Catalyst 9300',    'Production',  ARRAY['core'],              'online',   'discovery', 'serial:NX-SEED-0003', '{"deviceType":"switch","ports":48}'),
    ('DC-2', 'network', 'lon-fw-01',       '',                     '10.10.0.1',  '54.210.12.1',  'Fortinet',  'FortiGate 100F',   'Production',  ARRAY['edge'],              'online',   'manual',    'serial:NX-SEED-0004', '{"deviceType":"firewall"}'),
    ('DC-2', 'iot',     'lon-ups-01',      '',                     '10.10.9.10', NULL,           'APC',       'Smart-UPS SRT 5kVA','Production', ARRAY['power'],             'online',   'discovery', 'serial:NX-SEED-0005', '{"deviceType":"ups","capacityVA":5000}'),
    -- DC-3 Dubai (site is degraded)
    ('DC-3', 'server',  'app-worker-02',   'worker-02.example.com','10.20.3.30', NULL,           'HPE',       'ProLiant DL380',   'Staging',     ARRAY['worker','queue'],    'degraded', 'agent',     'serial:NX-SEED-0006', '{"os":"Ubuntu 22.04 LTS","provider":"On-prem","role":"worker"}'),
    ('DC-3', 'network', 'dxb-core-sw-01',  '',                     '10.20.0.2',  NULL,           'Juniper',   'EX4400',           'Production',  ARRAY['core'],              'degraded', 'discovery', 'serial:NX-SEED-0007', '{"deviceType":"switch","ports":48}'),
    ('DC-3', 'iot',     'dxb-temp-sensor-01','',                   '10.20.9.21', NULL,           'Axis',      'T8611',            'Production',  ARRAY['environment'],       'pending',  'discovery', 'serial:NX-SEED-0008', '{"deviceType":"temperature-sensor"}'),
    -- DC-4 Singapore
    ('DC-4', 'server',  'db-primary',      'db-01.example.com',    '10.30.2.20', NULL,           'Dell',      'PowerEdge R750',   'Production',  ARRAY['database','primary'],'online',   'agent',     'serial:NX-SEED-0009', '{"os":"Ubuntu 22.04 LTS","provider":"On-prem","role":"db"}'),
    ('DC-4', 'server',  'cache-server-01', 'cache-01.example.com', '10.30.1.25', NULL,           'Supermicro','SYS-1029P',        'Production',  ARRAY['cache','redis'],     'online',   'agent',     'serial:NX-SEED-0010', '{"os":"Ubuntu 24.04 LTS","provider":"On-prem","role":"cache"}'),
    ('DC-4', 'network', 'sin-rtr-01',      '',                     '10.30.0.1',  '54.210.13.1',  'Cisco',     'ISR 4451',         'Production',  ARRAY['edge','wan'],        'online',   'discovery', 'serial:NX-SEED-0011', '{"deviceType":"router"}'),
    ('DC-4', 'storage', 'sin-nas-01',      'nas-01.example.com',   '10.30.4.10', NULL,           'Synology',  'RS3621xs+',        'Production',  ARRAY['backup'],            'online',   'manual',    'serial:NX-SEED-0012', '{"capacityTB":96}'),
    -- DC-5 Sydney (site is offline)
    ('DC-5', 'server',  'backup-node-02',  'backup-02.example.com','10.40.8.12', NULL,           'HPE',       'ProLiant DL360',   'Production',  ARRAY['backup'],            'offline',  'agent',     'serial:NX-SEED-0013', '{"os":"Ubuntu 22.04 LTS","provider":"On-prem","role":"backup"}'),
    ('DC-5', 'network', 'syd-ap-01',       '',                     '10.40.0.50', NULL,           'Ubiquiti',  'U6 Pro',           'Office',      ARRAY['wifi'],              'offline',  'discovery', 'serial:NX-SEED-0014', '{"deviceType":"access-point"}')
) AS v(site_code, kind, name, hostname, ip, public_ip, vendor, model, environment, tags, status, source, external_id, attributes)
JOIN sites s ON s.code = v.site_code AND s.deleted_at IS NULL
ON CONFLICT (external_id) WHERE deleted_at IS NULL AND external_id IS NOT NULL DO NOTHING;

-- +goose Down
DELETE FROM resources WHERE external_id LIKE 'serial:NX-SEED-%';

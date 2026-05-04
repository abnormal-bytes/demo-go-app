INSERT INTO schema_versions (version, description) VALUES
(1, 'initial service schema')
ON CONFLICT (version) DO NOTHING;

INSERT INTO counters (name, value) VALUES
('homepage', 0)
ON CONFLICT (name) DO NOTHING;

INSERT INTO counters (name, value) VALUES
('homepage', 0)
ON CONFLICT (name) DO NOTHING;

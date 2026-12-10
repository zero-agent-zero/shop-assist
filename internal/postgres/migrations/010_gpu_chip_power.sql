-- Board power per graphics chip (e.g. "rtx 3050 8gb"), as the chip maker
-- (nvidia.com, amd.com, intel.com) states it. Card makers often list only a
-- recommended PSU, so every listing of a chip reuses one lookup.
CREATE TABLE gpu_chip_power (
    chip        text PRIMARY KEY CHECK (chip <> ''),
    power_watts integer NOT NULL CHECK (power_watts > 0 AND power_watts <= 1000),
    source_url  text NOT NULL CHECK (source_url LIKE 'https://%'),
    updated_at  timestamptz NOT NULL DEFAULT now()
);

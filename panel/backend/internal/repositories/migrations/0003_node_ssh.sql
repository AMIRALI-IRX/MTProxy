-- 0003: SSH auto-install. Only the host key fingerprint is stored (TOFU);
-- SSH passwords/keys are never persisted anywhere.
ALTER TABLE nodes ADD COLUMN IF NOT EXISTS ssh_host_key_fingerprint TEXT NOT NULL DEFAULT '';

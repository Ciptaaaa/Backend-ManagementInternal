DROP TABLE IF EXISTS audit_logs;
DROP TABLE IF EXISTS holidays;
DROP TABLE IF EXISTS leave_balances;
DROP TABLE IF EXISTS leave_types;
DROP TABLE IF EXISTS refresh_tokens;
DROP TABLE IF EXISTS users;

-- btree_gist sengaja tidak di-drop karena mungkin dipakai database/skema lain.

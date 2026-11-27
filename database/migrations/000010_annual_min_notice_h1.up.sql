UPDATE leave_types
SET min_notice_days = 1, updated_at = now()
WHERE code = 'ANNUAL';

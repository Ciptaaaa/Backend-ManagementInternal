UPDATE leave_types
SET min_notice_days = 2, updated_at = now()
WHERE code = 'ANNUAL';

DROP TRIGGER IF EXISTS leave_requests_guard_deducted ON leave_requests;
DROP FUNCTION IF EXISTS bob_guard_deducted_days();

DROP TRIGGER IF EXISTS leave_attachments_guard ON leave_attachments;
DROP FUNCTION IF EXISTS bob_guard_attachment_write();

DROP TABLE IF EXISTS leave_attachments;
DROP TABLE IF EXISTS leave_requests;

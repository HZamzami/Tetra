-- +goose Up
-- كدانة 1 changed hands; old calls keep the call-sign text they were logged with.
UPDATE contacts
SET name = 'سمير بن عبدالله المحمادي', phone = '556666506', phone_issue = '',
    updated_at = datetime('now', '+3 hours')
WHERE code = 'كدانة 1';

-- External agencies operators can tick when closing an incident (call_agencies);
-- names follow the reporting parties (الجهة) most common in the season's Malik tickets.
INSERT OR IGNORE INTO departments (name) VALUES ('جهات خارجية');
INSERT OR IGNORE INTO contacts (code, name, department_id, org_type, sort, created_at, updated_at)
SELECT x.code, '', (SELECT id FROM departments WHERE name = 'جهات خارجية'), 'external',
       (SELECT coalesce(max(sort), 0) FROM contacts) + x.n, datetime('now', '+3 hours'), datetime('now', '+3 hours')
FROM (SELECT 'الهلال الأحمر السعودي' AS code, 1 AS n UNION ALL SELECT 'الأمن العام', 2
      UNION ALL SELECT 'أمانة العاصمة المقدسة', 3 UNION ALL SELECT 'شركات الطوافة', 4
      UNION ALL SELECT 'وزارة الصحة', 5 UNION ALL SELECT 'الهيئة الملكية لمدينة مكة المكرمة والمشاعر المقدسة', 6
      UNION ALL SELECT 'شركة المياه الوطنية', 7 UNION ALL SELECT 'الشركة السعودية للكهرباء', 8) x
WHERE EXISTS (SELECT 1 FROM contacts);

-- +goose Down
SELECT 1;

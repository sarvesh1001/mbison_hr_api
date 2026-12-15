UPDATE hr_plans
SET is_active = false, is_public = false, updated_at = now()
WHERE code IN ('hr_starter', 'hr_growth');

UPDATE hr_companies
SET plan_code = 'hr_pro', updated_at = now()
WHERE plan_code IN ('hr_starter', 'hr_growth');
-- name: ListVacancies :many
SELECT * FROM vacancies
ORDER BY order_index ASC;

-- name: CountVacancies :one
SELECT COUNT(*) FROM vacancies;

-- name: ListActiveVacancies :many
SELECT * FROM vacancies
WHERE active = 1
ORDER BY order_index ASC;

-- name: CreateVacancy :one
INSERT INTO vacancies (
    id, title, department, salary, experience, schedule, responsibilities, requirements, benefits, active, order_index, created_at, updated_at
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP
)
RETURNING *;

-- name: UpdateVacancy :one
UPDATE vacancies
SET title = ?,
    department = ?,
    salary = ?,
    experience = ?,
    schedule = ?,
    responsibilities = ?,
    requirements = ?,
    benefits = ?,
    active = ?,
    order_index = ?,
    updated_at = CURRENT_TIMESTAMP
WHERE id = ?
RETURNING *;

-- name: ToggleVacancyActive :exec
UPDATE vacancies
SET active = CASE WHEN active = 1 THEN 0 ELSE 1 END,
    updated_at = CURRENT_TIMESTAMP
WHERE id = ?;

-- name: DeleteVacancy :exec
DELETE FROM vacancies
WHERE id = ?;

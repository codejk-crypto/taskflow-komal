-- Seed data for reviewer testing.
-- Uses pgcrypto's crypt() to generate a bcrypt hash compatible with Go's bcrypt library.
CREATE EXTENSION IF NOT EXISTS pgcrypto;

-- Seed user: test@example.com / password123
INSERT INTO users (id, name, email, password_hash, created_at)
VALUES (
    'a0eebc99-9c0b-4ef8-bb6d-6bb9bd380a11',
    'Test User',
    'test@example.com',
    crypt('password123', gen_salt('bf', 12)),
    NOW()
)
ON CONFLICT (email) DO NOTHING;

-- Seed project owned by the test user.
INSERT INTO projects (id, name, description, owner_id, created_at)
VALUES (
    'b1ffcd00-1d1c-4ef9-8c7e-7cc0ce491b22',
    'Demo Project',
    'A sample project seeded for reviewer testing',
    'a0eebc99-9c0b-4ef8-bb6d-6bb9bd380a11',
    NOW()
)
ON CONFLICT DO NOTHING;

-- Seed three tasks with different statuses.
INSERT INTO tasks (id, title, description, status, priority, project_id, created_by, created_at, updated_at)
VALUES
    (
        'c2cdde11-1e2d-4e10-8d8f-8dd1df502c33',
        'Set up CI pipeline',
        'Configure GitHub Actions for linting and tests',
        'done',
        'high',
        'b1ffcd00-1d1c-4ef9-8c7e-7cc0ce491b22',
        'a0eebc99-9c0b-4ef8-bb6d-6bb9bd380a11',
        NOW(),
        NOW()
    ),
    (
        'd3eef022-2f3e-4e11-8e9a-9ee2ef613d44',
        'Write API documentation',
        'Document all endpoints with request/response examples',
        'in_progress',
        'medium',
        'b1ffcd00-1d1c-4ef9-8c7e-7cc0ce491b22',
        'a0eebc99-9c0b-4ef8-bb6d-6bb9bd380a11',
        NOW(),
        NOW()
    ),
    (
        'e4fff033-3a4f-4e12-8f0a-0ff3fa724e55',
        'Add rate limiting',
        'Implement per-IP rate limiting on auth endpoints',
        'todo',
        'low',
        'b1ffcd00-1d1c-4ef9-8c7e-7cc0ce491b22',
        'a0eebc99-9c0b-4ef8-bb6d-6bb9bd380a11',
        NOW(),
        NOW()
    )
ON CONFLICT DO NOTHING;

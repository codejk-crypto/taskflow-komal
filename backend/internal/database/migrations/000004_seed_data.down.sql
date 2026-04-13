DELETE FROM tasks    WHERE id IN (
    'c2cdde11-1e2d-4e10-8d8f-8dd1df502c33',
    'd3eef022-2f3e-4e11-8e9a-9ee2ef613d44',
    'e4fff033-3a4f-4e12-8f0a-0ff3fa724e55'
);
DELETE FROM projects WHERE id  = 'b1ffcd00-1d1c-4ef9-8c7e-7cc0ce491b22';
DELETE FROM users    WHERE id  = 'a0eebc99-9c0b-4ef8-bb6d-6bb9bd380a11';

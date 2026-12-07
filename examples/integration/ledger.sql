-- Fictional fixture. Never run this seed against an existing canonical database.
CREATE TABLE work_items (
    task_id TEXT PRIMARY KEY, summary TEXT NOT NULL, assignee TEXT NOT NULL,
    status TEXT NOT NULL, updated_at TEXT NOT NULL, completion_ref TEXT
);
INSERT INTO work_items VALUES
('fixture:001', 'Review the example proposal', 'demo-agent', 'open', 'revision-1', NULL),
('fixture:002', 'Verify the example delivery', 'demo-agent', 'completed', 'revision-2', 'https://example.test/evidence/2');

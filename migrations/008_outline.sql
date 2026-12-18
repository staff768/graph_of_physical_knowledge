ALTER TABLE nodes ADD COLUMN outline JSONB, ADD COLUMN citations JSONB;
ALTER TABLE edges ADD COLUMN citations JSONB;
ALTER TABLE edges DROP CONSTRAINT edges_type_check;
ALTER TABLE edges ADD CONSTRAINT edges_type_check CHECK (type IN (
    'requires', 'part_of', 'formulates', 'used_in', 'derives', 'explains', 'causes', 'defines',
    'responsible_for', 'approves', 'reports_to', 'regulates', 'related'
));

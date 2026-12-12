ALTER TABLE nodes ADD COLUMN source_location JSONB;
ALTER TABLE nodes DROP CONSTRAINT nodes_type_check;
ALTER TABLE nodes ADD CHECK (type IN ('concept', 'law', 'quantity', 'formula', 'phenomenon'));
ALTER TABLE edges DROP CONSTRAINT edges_type_check;
ALTER TABLE edges ADD CHECK (type IN ('requires', 'part_of', 'formulates', 'used_in', 'derives', 'explains', 'causes', 'defines'));

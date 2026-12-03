BEGIN;

ALTER TABLE quotations
  ADD COLUMN IF NOT EXISTS topology JSONB NOT NULL DEFAULT '{}';

COMMENT ON COLUMN quotations.topology IS
  'Normalized quotation network topology nodes and links rendered into the PDF.';

COMMIT;

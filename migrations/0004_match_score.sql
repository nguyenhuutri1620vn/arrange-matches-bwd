-- Score of a finished match (one game). Both NULL when not recorded.
ALTER TABLE matches ADD COLUMN score_a INTEGER CHECK (score_a BETWEEN 0 AND 99);
ALTER TABLE matches ADD COLUMN score_b INTEGER CHECK (score_b BETWEEN 0 AND 99);

ALTER TABLE apps ADD COLUMN parts_json TEXT NOT NULL DEFAULT '[]'
    CHECK (json_type(parts_json) = 'array' AND json_array_length(parts_json) <= 8);
ALTER TABLE apps ADD COLUMN part_states_json TEXT NOT NULL DEFAULT '{}'
    CHECK (json_type(part_states_json) = 'object');

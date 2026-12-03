-- The inner volume of an equipment model in litres (next to its dimensions); NULL — unknown.
ALTER TABLE equipment_models ADD COLUMN volume_l INT CHECK (volume_l BETWEEN 1 AND 100000);

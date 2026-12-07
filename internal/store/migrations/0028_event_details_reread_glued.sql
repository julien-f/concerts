-- La Belle Électrique's event pages whose description glues a heading to its paragraph
-- (« LémanLéman », « SauvageAloïse ») are read again: stored before the meta-description line
-- breaks and the repeated-heading rule. ASCII-only GLOB, as the stored glues are; an artist name
-- with an inner capital (« JeanJass ») is read again too, which is harmless.
UPDATE event_details SET read_at = NULL
WHERE source = 'belle-electrique' AND description GLOB '*[a-z][A-Z]*';

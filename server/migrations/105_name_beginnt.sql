-- ============================================================================
-- 105_name_beginnt.sql – einheitliche Namenssuche "beginnt mit".
--
-- name_beginnt(nachname, vorname, suchtext):
--   leer               -> true
--   "Nach, Vor"        -> Nachname beginnt mit "Nach" UND Vorname mit "Vor"
--                         (", Vor" = nur Vorname; "Nach," = nur Nachname)
--   ohne Komma         -> Nachname ODER Vorname beginnt mit dem Text
-- Gross-/Kleinschreibung egal, keine LIKE-Sonderzeichen (starts_with).
-- Verwendet von allen Namenssuchen (Server, Preisanzeige); die Browser-
-- Filter benutzen dieselbe Regel (settings.js nameBeginnt).
-- ============================================================================
CREATE OR REPLACE FUNCTION name_beginnt(nach text, vor text, q text) RETURNS boolean
LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
  SELECT CASE
    WHEN btrim(coalesce(q, '')) = '' THEN true
    WHEN position(',' in q) > 0 THEN
         starts_with(lower(coalesce(nach, '')), lower(btrim(split_part(q, ',', 1))))
     AND starts_with(lower(coalesce(vor, '')),  lower(btrim(substr(q, position(',' in q) + 1))))
    ELSE starts_with(lower(coalesce(nach, '')), lower(btrim(q)))
      OR starts_with(lower(coalesce(vor, '')),  lower(btrim(q)))
  END
$$;

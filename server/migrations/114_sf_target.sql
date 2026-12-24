-- ============================================================================
-- 114_sf_target.sql – Scheibe Nr. 8: 10 m Pistole Schnellfeuerteil
-- (z. B. fuer den LP-Mehrkampf 2.17). Ringe 5..10, Treffer ausserhalb des
-- 5er-Rings zaehlen 0. Innenzehner Ø 11,0 mm. Der Name enthaelt das Kuerzel
-- SF (Stand-PC-Scheibe 8, siehe target_geometry.go / standpc/targets.go) und
-- bewusst NICHT "LP", sonst wuerde die Praezisionsscheibe gewaehlt.
-- ============================================================================
BEGIN;
INSERT INTO targets (id, name, description, card_width_mm, card_height_mm, inner_ten_d_mm, caliber_mm, edge_scoring)
VALUES ('00000000-0000-0000-0000-00000000e010', 'SF 10m Pistole Schnellfeuer',
        'Scheibe Nr. 8, 10 m Pistole Schnellfeuerteil (Ringe 5–10)', 170, 170, 11.0, 4.5, true)
ON CONFLICT (id) DO NOTHING;
INSERT INTO target_rings (target_id, ring_value, diameter_mm) VALUES
  ('00000000-0000-0000-0000-00000000e010', 10,  22.0),
  ('00000000-0000-0000-0000-00000000e010',  9,  48.5),
  ('00000000-0000-0000-0000-00000000e010',  8,  75.0),
  ('00000000-0000-0000-0000-00000000e010',  7, 101.5),
  ('00000000-0000-0000-0000-00000000e010',  6, 128.0),
  ('00000000-0000-0000-0000-00000000e010',  5, 154.5)
ON CONFLICT (target_id, ring_value) DO NOTHING;
COMMIT;

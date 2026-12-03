-- Drops the roles an earlier template left in the demo's own cluster: the role admin
-- (hatamoto_role_admin_<id>) and the plugin roles (hm_p_<id>_<name>) of the instance ids you name. Every
-- template rebuild (an upgrade) runs the bootstrap on an empty database, which gives a new instance
-- id and so a new set; the old ones would pile up. Several demos share this cluster, so the caller says
-- which ids are stale: read each one BEFORE its databases are dropped
--
--   select left(id, 8) from hatamoto_instance;
--
-- then, as the cluster's superuser AFTER the old demo and template databases are dropped (a role that
-- still owns objects cannot be dropped):
--
--   sudo -u hatamoto-demo-pg psql -X -h /run/hatamoto-demo-pg -p 5442 -U postgres -v ON_ERROR_STOP=1 \
--     -v ids=aaaa1111[,bbbb2222] -f drop-stale-roles.sql
--
-- Without ids it drops nothing: it lists every id found in role names, "live" when an existing
-- database still depends on one of its roles (owns objects, or holds a grant), else "stale".
-- It refuses an id that is live (nothing is dropped), and an id that is not 8 hex digits.
-- It only ever matches those two name patterns, in this cluster, for the ids given; the demos' own logins
-- are not touched.
\set ON_ERROR_STOP on
SELECT current_setting('cluster_name') = 'hatamoto-demo' AS is_demo_cluster \gset
\if :is_demo_cluster
\else
  \echo 'drop-stale-roles.sql: this is not the hatamoto-demo cluster; nothing was done'
  \quit
\endif
\if :{?ids}
\else
  \set ids ''
\endif
SELECT :'ids' = '' AS list_only, :'ids' ~ '^[0-9a-f]{8}(,[0-9a-f]{8})*$' AS ids_ok \gset

-- every instance role in the cluster with its id, and whether an existing database still depends on it
-- (it owns an object there, or holds a grant on the database itself)
CREATE TEMP VIEW instance_roles AS
  SELECT r.rolname, r.id8,
         EXISTS (SELECT 1 FROM pg_shdepend d
                  WHERE d.refclassid = 'pg_authid'::regclass AND d.refobjid = r.oid
                    AND (d.dbid IN (SELECT oid FROM pg_database)
                         OR (d.classid = 'pg_database'::regclass AND d.objid IN (SELECT oid FROM pg_database)))) AS live
  FROM (SELECT oid, rolname,
               coalesce(substring(rolname from '^hm_p_([0-9a-f]{8})_'),
                        substring(rolname from '^hatamoto_role_admin_([0-9a-f]{8})$')) AS id8
          FROM pg_roles
         WHERE rolname ~ '^(hm_p_[0-9a-f]{8}_|hatamoto_role_admin_[0-9a-f]{8}$)') r;

\if :list_only
  SELECT id8, CASE WHEN bool_or(live) THEN 'live' ELSE 'stale' END AS state, count(*) AS roles
    FROM instance_roles GROUP BY id8 ORDER BY id8;
  \echo 'drop-stale-roles.sql: no ids given; nothing was dropped (pass -v ids=<id8>[,<id8>])'
  \quit
\endif
\if :ids_ok
\else
  DO $$ BEGIN RAISE EXCEPTION 'drop-stale-roles.sql: ids must be 8 hex digits, comma separated'; END $$;
\endif

-- psql variables are not expanded inside a $$ body: hand the ids over as a setting
SELECT set_config('demo.ids', :'ids', false) \gset
-- the live check and the drops are one statement, so one transaction: a refused id drops nothing
DO $$
DECLARE r record;
BEGIN
  FOR r IN SELECT DISTINCT id8 FROM instance_roles WHERE live AND id8 = ANY (string_to_array(current_setting('demo.ids'), ',')) LOOP
    RAISE EXCEPTION 'drop-stale-roles.sql: id % is still used by a database; nothing was dropped', r.id8;
  END LOOP;
  FOR r IN SELECT rolname FROM instance_roles WHERE id8 = ANY (string_to_array(current_setting('demo.ids'), ','))
            ORDER BY (rolname LIKE 'hm\_p\_%') DESC, rolname LOOP
    EXECUTE format('DROP OWNED BY %I', r.rolname);  -- its grants on server parameters and shared objects
    EXECUTE format('DROP ROLE %I', r.rolname);
    RAISE NOTICE 'dropped role %', r.rolname;
  END LOOP;
END $$;

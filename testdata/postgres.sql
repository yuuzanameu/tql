-- Fixtures for the opt-in Postgres tests (internal/source/postgres). Load into an
-- empty throwaway database, then:
--   TQL_POSTGRES_TEST=postgres://user:pw@localhost:55432/tqldb go test ./internal/source/postgres
CREATE SCHEMA shop; CREATE SCHEMA "Odd Schema";
CREATE TABLE shop.customers (id serial PRIMARY KEY, name text NOT NULL, email text, tags text[], meta jsonb, active bool, joined timestamptz DEFAULT now(), balance numeric(10,2));
INSERT INTO shop.customers (name,email,tags,meta,active,balance) SELECT 'cust '||g, CASE WHEN g%7=0 THEN NULL ELSE 'c'||g||'@x.io' END, ARRAY['a','b'||g], jsonb_build_object('n',g,'nested',jsonb_build_object('ok',true)), g%2=0, g*1.5 FROM generate_series(1,250) g;
CREATE TABLE shop.orders (id bigserial PRIMARY KEY, customer_id int REFERENCES shop.customers(id), total numeric);
INSERT INTO shop.orders (customer_id,total) SELECT (g%250)+1, g FROM generate_series(1,120) g;
CREATE VIEW shop.big_customers AS SELECT * FROM shop.customers WHERE id>200;
CREATE TABLE public.nopk (a int, b text); INSERT INTO public.nopk VALUES (1,'x'),(2,NULL);
CREATE TABLE "Odd Schema"."We ird""name" (x int PRIMARY KEY); INSERT INTO "Odd Schema"."We ird""name" VALUES (1);
CREATE TABLE shop.events (id int, at timestamp) PARTITION BY RANGE (id); CREATE TABLE shop.events_1 PARTITION OF shop.events FOR VALUES FROM (0) TO (100);
COMMENT ON COLUMN shop.customers.email IS 'login address';
CREATE TABLE shop.gen (id int GENERATED ALWAYS AS IDENTITY PRIMARY KEY, a int, b int GENERATED ALWAYS AS (a * 2) STORED);
CREATE TABLE shop.pairs (a int, b int, PRIMARY KEY (a, b));
CREATE TABLE public.uses_pairs (id int PRIMARY KEY, x int, y int, CONSTRAINT uses_pairs_fk FOREIGN KEY (x, y) REFERENCES shop.pairs (a, b) ON UPDATE CASCADE ON DELETE SET NULL);
ANALYZE;

CREATE TABLE public.guc_probe (
    id serial PRIMARY KEY,
    note text,
    seen_session jsonb
);

CREATE FUNCTION public.guc_probe_capture() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    NEW.seen_session := nullif(current_setting('hasura.user', true), '')::jsonb;
    RETURN NEW;
END;
$$;

CREATE TRIGGER guc_probe_capture BEFORE INSERT ON public.guc_probe
    FOR EACH ROW EXECUTE FUNCTION public.guc_probe_capture();

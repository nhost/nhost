/// <reference types="vite/client" />

interface ImportMetaEnv {
  readonly VITE_NHOST_REGION: string | undefined;
  readonly VITE_NHOST_SUBDOMAIN: string | undefined;
  readonly VITE_ENV: string | undefined;
  readonly VITE_OAUTH2_TRUSTED_CLIENT_IDS: string | undefined;
  readonly VITE_OAUTH2_ALLOWED_THIRD_PARTY_CLIENT_IDS: string | undefined;
  readonly VITE_OAUTH2_THIRD_PARTY_SCOPES: string | undefined;
}

interface ImportMeta {
  readonly env: ImportMetaEnv;
}

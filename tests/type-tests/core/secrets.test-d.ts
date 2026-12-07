import { defineConfig, defineTool, secret, Platform } from "@alexgorbatchev/dotfiles";
import type { SecretEnvRef, IOnePasswordRefOptions, OnePasswordRef } from "@alexgorbatchev/dotfiles";
import { expectError, expectType } from "tsd";

// Valid: secret() returns SecretEnvRef and can be exported/shared across modules
const sharedRef = secret("1password", "op://Personal/GitHub/token", { account: "personal" });
expectType<SecretEnvRef>(sharedRef);
expectType<OnePasswordRef>(sharedRef.ref);

const opts: IOnePasswordRefOptions = { account: "work", optional: true };
const optionalRef = secret("1password", "op://Work/API/key", opts);
expectType<SecretEnvRef>(optionalRef);

// Valid: 4-segment refs (with section), query parameters, and structured template literals
const sectionRef = secret("1password", "op://Production/Database/connection/password");
expectType<SecretEnvRef>(sectionRef);

const queryRef = secret("1password", "op://Development/GitHub/password?attribute=otp");
expectType<SecretEnvRef>(queryRef);

declare const vault: string;
declare const item: string;
declare const field: string;
const templateRef = secret("1password", `op://${vault}/${item}/${field}`);
expectType<SecretEnvRef>(templateRef);

// Valid: mixing static strings and secret() inside shell.env()
defineTool((install) =>
  install("manual")
    .shell((shell) =>
      shell.env({
        PLAIN_VAR: "value",
        GH_TOKEN: sharedRef,
        OPENAI_API_KEY: secret("1password", "op://Dev/OpenAI/api-key"),
      }),
    )
    .platform(Platform.MacOS, (pInstall) =>
      pInstall().zsh((shell) =>
        shell.env({
          MAC_SECRET: optionalRef,
        }),
      ),
    ),
);

// Invalid: malformed op:// secret references
expectError(secret("1password", "Personal/GitHub/token"));
expectError(secret("1password", "op://Personal"));
expectError(secret("1password", "op://Personal/GitHub"));
declare const untypedRef: string;
expectError(secret("1password", untypedRef));

// Invalid: unknown secret() option
expectError(secret("1password", "op://Vault/Item/field", { unknownOpt: true }));
expectError(secret("1password", "op://Vault/Item/field", { account: true }));
expectError(secret("1password", "op://Vault/Item/field", { optional: "yes" }));
expectError(secret("unknown", "op://Vault/Item/field"));

// Invalid: numeric value in shell.env()
expectError(defineTool((install) => install("manual").zsh((shell) => shell.env({ COUNT: 42 }))));

// Valid: project-level secrets config
defineConfig(() => ({
  secrets: {
    onePassword: {
      command: "op",
      mode: "auto",
      account: "personal",
      prompt: false,
      timeout: 15000,
    },
    cache: {
      enabled: true,
      ttl: 0,
    },
  },
  platform: [
    {
      match: [{ os: "linux" }],
      config: {
        secrets: {
          onePassword: {
            mode: "service",
          },
        },
      },
    },
  ],
}));

// Invalid: unsupported onePassword mode at top-level or inside platform override
expectError(
  defineConfig(() => ({
    secrets: {
      onePassword: {
        mode: "invalid-mode",
      },
    },
  })),
);

expectError(
  defineConfig(() => ({
    platform: [
      {
        match: [{ os: "linux" }],
        config: {
          secrets: {
            onePassword: {
              mode: "invalid-mode",
            },
          },
        },
      },
    ],
  })),
);

// Invalid: unknown property under secrets
expectError(
  defineConfig(() => ({
    secrets: {
      unknownSection: {},
    },
  })),
);

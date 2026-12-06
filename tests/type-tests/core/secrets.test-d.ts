import { defineConfig, defineTool, op, Platform } from "@alexgorbatchev/dotfiles";
import type { ISecretEnvRef, IOnePasswordRefOptions } from "@alexgorbatchev/dotfiles";
import { expectError, expectType } from "tsd";

// Valid: op() returns ISecretEnvRef and can be exported/shared across modules
const sharedRef = op("op://Personal/GitHub/token", { account: "personal" });
expectType<ISecretEnvRef>(sharedRef);

const opts: IOnePasswordRefOptions = { account: "work", optional: true };
const optionalRef = op("op://Work/API/key", opts);
expectType<ISecretEnvRef>(optionalRef);

// Valid: mixing static strings and op() inside shell.env()
defineTool((install) =>
  install("manual")
    .shell((shell) =>
      shell.env({
        PLAIN_VAR: "value",
        GH_TOKEN: sharedRef,
        OPENAI_API_KEY: op("op://Dev/OpenAI/api-key"),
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

// Invalid: unknown op() option
expectError(op("op://Vault/Item/field", { unknownOpt: true }));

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

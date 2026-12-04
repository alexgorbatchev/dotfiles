import { expectError } from "tsd";
import { defineConfig, definePlugin, defineTool, Platform } from "@alexgorbatchev/dotfiles";

const skills = definePlugin({
  installer: {
    installSkill({ installer, tool, source }, skill: string = tool.toolName) {
      installer.hook("after-install", ({ log }) => log.info(source.repo ?? skill));
    },
  },
});
const aliases = definePlugin({
  shell: {
    shortcut({ shell }, name: string) {
      shell.aliases({ [name]: "git status" });
    },
  },
});
const project = defineConfig(() => ({}))
  .use(skills)
  .use(aliases);
project.defineTool((install) => {
  install("manual")
    .bin("test")
    .installSkill()
    .platform(Platform.Linux, (linux) =>
      linux("manual")
        .installSkill("alternate")
        .bash((shell) => shell.functions({ example: "true" }).shortcut("gs").sourceFunction("example")),
    );
  expectError(install().installSkill(123));
  expectError(install().shortcut("gs"));
  install().shell((shell) => expectError(shell.shortcut(false)));
});
defineTool((install) => expectError(install().installSkill()));

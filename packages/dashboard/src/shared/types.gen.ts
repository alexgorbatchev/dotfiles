/* Do not change, this code is generated from Golang structs */

export interface CacheConfig {
  enabled?: boolean;
  ttl: number;
}
export interface HostConfig {
  host: string;
  cache: CacheConfig;
  token: string;
  userAgent: string;
}
export interface PathsConfig {
  homeDir: string;
  dotfilesDir: string;
  targetDir: string;
  generatedDir: string;
  toolConfigsDir: string | string[];
  shellScriptsDir: string;
  binariesDir: string;
  devToolsDir: string;
}
export interface SystemConfig {
  sudoPrompt: string;
}
export interface CargoHostConfig {
  host: string;
  cache: CacheConfig;
  token: string;
}
export interface CargoReleaseHostConfig {
  host: string;
  token: string;
}
export interface CargoConfig {
  cratesIo: CargoHostConfig;
  githubRaw: CargoHostConfig;
  githubRelease: CargoReleaseHostConfig;
  userAgent: string;
}
export interface DownloaderConfig {
  pruneCache?: boolean;
  timeout: number;
  retryCount: number;
  retryDelay: number;
  cache: CacheConfig;
}
export interface CatalogConfig {
  generate: boolean;
  filePath: string;
}
export interface ShellInstallConfig {
  zsh?: string;
  bash?: string;
  powershell?: string;
}
export interface FeaturesConfig {
  catalog: CatalogConfig;
  shellInstall?: ShellInstallConfig;
}
export interface OnePasswordConfig {
  command?: string;
  mode?: string;
  account?: string;
  prompt?: boolean;
  timeout?: number;
}
export interface SecretsConfig {
  onePassword: OnePasswordConfig;
  cache: CacheConfig;
}
export interface SecretEnvRef {
  __dotfilesSecret: string;
  ref: string;
  account?: string;
  optional?: boolean;
}
export interface AIConfig {
  harness?: string[];
}
export interface ProjectConfig {
  paths: PathsConfig;
  system: SystemConfig;
  github: HostConfig;
  cargo: CargoConfig;
  downloader: DownloaderConfig;
  features: FeaturesConfig;
  ai: AIConfig;
  secrets: SecretsConfig;
}
export interface BinaryConfig {
  name: string;
  pattern: string;
  shim?: boolean;
}
export interface SymlinkConfig {
  source: string;
  target: string;
  mode?: string;
}
export interface CopyConfig {
  source: string;
  target: string;
  mode?: string;
  conflict?: string;
}
export interface ShellScript {
  kind: string;
  value: string;
}
export interface ShellTypeConfig {
  scripts?: ShellScript[];
  aliases?: { [key: string]: string };
  env?: { [key: string]: string };
  secretEnv?: { [key: string]: SecretEnvRef };
  functions?: { [key: string]: string };
  paths?: any[];
  completions?: any;
}
export interface ShellConfigs {
  zsh?: ShellTypeConfig;
  bash?: ShellTypeConfig;
  powershell?: ShellTypeConfig;
}
export interface ToolConfigUpdateCheck {
  enabled?: boolean;
  constraint?: string;
}
export interface TemplateConfig {
  source: string;
  target: string;
  variables?: { [key: string]: any };
  mode?: string;
  conflict?: string;
}
export interface BlockConfig {
  target: string;
  id: string;
  content?: string;
  mode?: string;
  position?: string;
  conflict?: string;
}
export interface DirectoryConfig {
  path: string;
  mode?: string;
}
export interface InactivePlatformConfig {
  platforms?: number;
  architectures?: number;
  branch?: string;
  name?: string;
  version?: string;
  configFilePath?: string;
  binaries?: any[];
  dependencies?: string[];
  disabled?: boolean;
  hostname?: string;
  sudo?: boolean;
  shellConfigs?: ShellConfigs;
  symlinks?: SymlinkConfig[];
  copies?: CopyConfig[];
  directories?: DirectoryConfig[];
  blocks?: BlockConfig[];
  templates?: TemplateConfig[];
  updateCheck?: ToolConfigUpdateCheck;
  installationMethod?: string;
  installParams?: { [key: string]: any };
}
export interface ToolConfig {
  name: string;
  version?: string;
  configFilePath?: string;
  binaries?: any[];
  dependencies?: string[];
  disabled?: boolean;
  hostname?: string;
  sudo?: boolean;
  shellConfigs?: ShellConfigs;
  symlinks?: SymlinkConfig[];
  copies?: CopyConfig[];
  directories?: DirectoryConfig[];
  blocks?: BlockConfig[];
  templates?: TemplateConfig[];
  updateCheck?: ToolConfigUpdateCheck;
  inactivePlatformConfigs?: InactivePlatformConfig[];
  installationMethod?: string;
  installParams?: { [key: string]: any };
}

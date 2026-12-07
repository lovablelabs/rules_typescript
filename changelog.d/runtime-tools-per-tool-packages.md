### Added

- **`ts_runtime_tools` scopes a tool by its own npm packages.** `tool_packages`
  maps an environment variable to the package names that attach its tool in
  place of `packages`. One toolchain resolves per target, so every tool of a
  workspace shares one `packages` list, and a browser that only puppeteer
  programs launch reached every program that needs `jq`. Now each tool reaches
  the programs that can spawn it. `RuntimeToolsInfo` carries `tool_packages`
  and `tool_runfiles`. docs/guides/runtime-tools.md.

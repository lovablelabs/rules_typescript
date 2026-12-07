### Added

- **`ts_runtime_tools_set` hands out several `ts_runtime_tools`, each by its own
  `packages`.** One toolchain resolves per target, so a workspace listed every
  tool in one `ts_runtime_tools`, and its one `packages` list decided for all of
  them: a browser only Playwright programs launch reached every program that
  needs `jq`. A set takes `ts_runtime_tools` targets as `tools`, and a program
  gets the tools of each member whose `packages` match. Two members that set
  one variable fail analysis. `ts_runtime_tools` alone works as before.
  `RuntimeToolsInfo` carries the members as `groups`. docs/guides/runtime-tools.md.

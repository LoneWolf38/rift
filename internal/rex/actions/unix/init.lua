-- rift for Rex on macOS and Linux. Loaded by require("rift") in init.lua.
-- Installed by `rift rex install`; reinstalling replaces this file.
local core = require("rift.core")

-- The rift binary, written in when the actions were installed.
local RIFT = "{{RIFT}}"

core.register(RIFT)

return core

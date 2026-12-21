-- rift for Rex on Windows. Loaded by require("rift") in %AppData%\rex\init.lua.
-- Installed by `rift rex install`; reinstalling replaces this file.
local core = require("rift.core")

-- The rift.exe binary, written in when the actions were installed. rift runs directly,
-- without cmd.exe or a shell, so paths with spaces need no quoting.
local RIFT = "{{RIFT}}"

core.register(RIFT)

return core

-- rift.core: helpers shared by the Rex actions on every platform.
-- Installed by `rift rex install`; reinstalling replaces this file.
local M = {}

M.TERMINAL = "com.superlogical.terminal"
M.MAX_ITEMS = 2000

-- Where rift opens: "split" below the focused terminal, or "window" for a new tab.
-- Change it after require("rift"), e.g. require("rift.core").open_in = "window".
M.open_in = "split"

function M.run(cwd, argv, opts)
	opts = opts or {}
	local result, err = rex.exec(argv, { cwd = cwd, timeout = opts.timeout or 15 })
	if not result then
		error(err, 0)
	end
	if not result.ok and not opts.allow_fail then
		error(result.stderr ~= "" and result.stderr or (argv[1] .. " failed"), 0)
	end
	return result
end

function M.git(cwd, ...)
	return M.run(cwd, { "git", ... }).stdout
end

-- succeeds reports whether a git command exits 0, as `git diff --quiet` does when clean.
function M.succeeds(cwd, ...)
	return M.run(cwd, { "git", ... }, { allow_fail = true }).ok
end

function M.trim(text)
	return (text:gsub("%s+$", ""))
end

function M.split(data, sep)
	local values = {}
	for value in (data .. sep):gmatch("([^" .. sep .. "]*)" .. sep) do
		if value ~= "" then
			values[#values + 1] = value
		end
	end
	return values
end

-- terminal_cwd returns the focused terminal's folder: from shell integration (OSC 7)
-- when the shell reports it, otherwise from the foreground process.
function M.terminal_cwd(ctx)
	if not ctx.block_id then
		error("Focus a terminal inside a Git repository first", 0)
	end
	local result = rex.block.call(M.TERMINAL, "pwd", { block_id = ctx.block_id }) or {}
	local cwd = result.pwd or result.cwd or result.path
	if type(cwd) ~= "string" or cwd == "" then
		local process = rex.block.call(M.TERMINAL, "process", { block_id = ctx.block_id }) or {}
		cwd = process.foreground and process.foreground.cwd
	end
	if type(cwd) ~= "string" or cwd == "" then
		error("Could not determine the terminal's folder", 0)
	end
	return cwd
end

-- repo returns the focused terminal's folder and the top of the Git repository holding it.
function M.repo(ctx)
	local cwd = M.terminal_cwd(ctx)
	local root = M.trim(M.run(cwd, { "git", "rev-parse", "--show-toplevel" }, { allow_fail = true }).stdout)
	if root == "" then
		error("The focused terminal is not inside a Git repository", 0)
	end
	return cwd, root
end

-- pick asks with a picker. It returns the chosen id or typed text, or nil when cancelled.
function M.pick(opts)
	local answer, reason, detail = rex.ui.pick(opts)
	if type(answer) == "table" then
		answer = answer.text
	end
	if answer and answer ~= "" then
		return answer
	end
	if reason and reason ~= "cancelled" and reason ~= "timeout" then
		error(detail or ("Could not show the picker (" .. tostring(reason) .. ")"), 0)
	end
	return nil
end

function M.file_items(root)
	local items = {}
	for _, path in ipairs(M.split(M.git(root, "ls-files", "-z"), "\0")) do
		if #items >= M.MAX_ITEMS then
			break
		end
		local dir, name = path:match("^(.*)/([^/]+)$")
		items[#items + 1] = { id = path, title = name or path, subtitle = dir, icon = "document" }
	end
	return items
end

function M.revision_items(root, skip)
	local current = M.trim(M.git(root, "branch", "--show-current"))
	local refs = M.git(root, "for-each-ref", "--sort=-committerdate",
		"--format=%(refname:short)\t%(refname:rstrip=-2)\t%(committerdate:relative)\t%(subject)",
		"refs/heads", "refs/remotes", "refs/tags")
	local kinds = { ["refs/heads"] = "branch", ["refs/remotes"] = "remote", ["refs/tags"] = "tag" }
	local items = {}
	for _, line in ipairs(M.split(refs, "\n")) do
		local name, kind, when, subject = line:match("^([^\t]*)\t([^\t]*)\t([^\t]*)\t(.*)$")
		if name and name ~= skip and not name:match("/HEAD$") and #items < M.MAX_ITEMS then
			local label = name == current and "current branch" or kinds[kind] or kind
			items[#items + 1] = { id = name, title = name, subtitle = label .. " · " .. when, detail = subject }
		end
	end
	return items
end

-- open runs rift with args in a new terminal block, started in cwd. The block closes
-- when rift exits; after an error rift waits for Enter so the message stays readable.
function M.open(ctx, binary, cwd, args, label)
	local argv = { binary }
	for _, arg in ipairs(args) do
		argv[#argv + 1] = arg
	end
	local layout = rex.layout.block({
		flavor = M.TERMINAL .. ".shell",
		label = label,
		options = { command = argv, cwd = cwd, shell = "none", env = { RIFT_ACTION = "1" } },
	})
	local session = ctx.session_id or rex.session_id
	if M.open_in == "window" then
		return rex.call("session.new_window", { session_id = session, layout = layout })
	end
	return rex.call("session.new_split", {
		session_id = session,
		anchor_id = ctx.block_id,
		direction = "vertical",
		side = "after",
		ratio = 0.25,
		focus = true,
		layout = layout,
	})
end

-- register adds the three rift actions. Each platform's init.lua calls it with the
-- path of its rift binary.
function M.register(binary)
	rex.action({
		name = "rift_show_changes",
		title = "rift: Show Changes",
		description = "Show the Git changes in the focused terminal's repository",
		category = "Git",
		run = function(ctx)
			local cwd, root = M.repo(ctx)
			local unstaged = not M.succeeds(root, "diff", "--quiet")
			local staged = not M.succeeds(root, "diff", "--cached", "--quiet")
			if not unstaged and not staged then
				return { message = "No changes in " .. root }
			end
			local args = { "diff" }
			if staged and not unstaged then
				args[2] = "--cached"
			elseif staged and unstaged then
				local choice = M.pick({
					title = "rift: Which changes?",
					items = {
						{ id = "unstaged", title = "Unstaged changes", subtitle = "Index → working tree" },
						{ id = "staged", title = "Staged changes", subtitle = "HEAD → index" },
					},
				})
				if not choice then
					return
				end
				if choice == "staged" then
					args[2] = "--cached"
				end
			end
			M.open(ctx, binary, cwd, args, "rift diff")
		end,
	})

	rex.action({
		name = "rift_resolve_conflicts",
		title = "rift: Resolve Conflicts",
		description = "Open the merge editor for the focused terminal's repository",
		category = "Git",
		run = function(ctx)
			local cwd, root = M.repo(ctx)
			if M.trim(M.git(root, "diff", "--name-only", "--diff-filter=U")) == "" then
				return { message = "No unmerged files in " .. root }
			end
			M.open(ctx, binary, cwd, { "merge" }, "rift merge")
		end,
	})

	rex.action({
		name = "rift_compare_revisions",
		title = "rift: Compare File Between Revisions…",
		description = "Pick a tracked file and two revisions, then show that file's diff",
		category = "Git",
		args = { file = "string?", source = "string?", target = "string?" },
		run = function(ctx, args)
			local cwd, root = M.repo(ctx)
			local file = args.file or M.pick({
				title = "rift: File to compare",
				placeholder = "Search tracked files, or type a path…",
				allow_other = true,
				items = M.file_items(root),
			})
			if not file then
				return
			end
			local source = args.source or M.pick({
				title = "rift: Source revision (Before)",
				placeholder = "Search branches and tags, or type any revision…",
				allow_other = true,
				items = M.revision_items(root),
			})
			if not source then
				return
			end
			local target = args.target or M.pick({
				title = "rift: Destination revision (After) — vs " .. source,
				placeholder = "Search branches and tags, or type any revision…",
				allow_other = true,
				items = M.revision_items(root, source),
			})
			if not target then
				return
			end
			for _, rev in ipairs({ source, target }) do
				if not M.succeeds(root, "rev-parse", "--verify", "--quiet", rev .. "^{commit}") then
					error("Unknown revision: " .. rev, 0)
				end
			end
			local pathspec = ":(top,literal)" .. file
			if M.succeeds(root, "diff", "--quiet", source, target, "--", pathspec) then
				return { message = file .. " is the same in " .. source .. " and " .. target }
			end
			M.open(ctx, binary, cwd, { "diff", "--rev", source, target, "--", pathspec }, "rift diff")
			return { file = file, source = source, target = target }
		end,
	})
end

return M

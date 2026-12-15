-- Claudesaurus for Rex: command palette actions that open Claudesaurus in a new pane beside or
-- below the focused one, or start a new thread in a project tab.
--
-- Claudesaurus installs this itself when it runs or with `claudesaurus --setup`: it copies this
-- file to plugins/claudesaurus/init.lua in Rex's config folder and loads it from init.lua with
--
--   dofile("/path/to/plugins/claudesaurus/init.lua").setup({ command = { "/path/to/claudesaurus" } })
--
-- `claudesaurus --remove-rex-actions` takes it out again.

local M = {}

local SHELL = "com.superlogical.terminal.shell"
local TERMINAL = "com.superlogical.terminal"

local function file_path(url)
  if type(url) ~= "string" then return nil end
  local path = url:match("^file://[^/]*(/.*)$")
  if path == nil then return nil end
  return (path:gsub("%%(%x%x)", function(hex)
    return string.char(tonumber(hex, 16))
  end))
end

-- Where the program in front of the pane works, or else where its shell last was.
local function cwd(ctx)
  if ctx.block_id == nil then return nil end
  local info = rex.block.call(TERMINAL, "process", { block_id = ctx.block_id })
  if type(info) == "table" and type(info.foreground) == "table"
    and type(info.foreground.cwd) == "string" and info.foreground.cwd ~= "" then
    return info.foreground.cwd
  end
  local pwd = rex.block.call(TERMINAL, "pwd", { block_id = ctx.block_id })
  if type(pwd) ~= "table" then return nil end
  return file_path(pwd.pwd)
end

-- "horizontal" puts the new pane beside the focused one, "vertical" below it.
local function open(ctx, command, direction)
  local options = { command = command }
  local dir = cwd(ctx)
  if dir ~= nil and dir ~= "" then options.cwd = dir end
  local layout = { block = { flavor = SHELL, label = "Claudesaurus", options = options } }
  local _, err
  if ctx.block_id == nil then
    _, err = rex.session.new_window{ window_label = "Claudesaurus", layout = layout, focus = true }
  else
    _, err = rex.session.new_split{
      anchor_id = ctx.block_id,
      direction = direction,
      side = "after",
      focus = true,
      layout = layout,
    }
  end
  if err ~= nil then error("claudesaurus: couldn't open a pane: " .. tostring(err), 0) end
end

local function run(argv, dir)
  local result, err = rex.exec(argv, { cwd = dir, timeout = 10 })
  if not result then error(err, 0) end
  if not result.ok then error(result.stderr ~= "" and result.stderr or argv[1] .. " failed", 0) end
  return result.stdout
end

local function exists(path)
  local result, err = rex.exec({ "test", "-e", path }, { timeout = 10 })
  if not result then error(err, 0) end
  return result.ok
end

local function prompt(answer, why, detail)
  if not answer and why ~= "cancelled" and why ~= "timeout" then
    error(detail or why or "Project picker unavailable", 0)
  end
  return answer
end

local function basename(path)
  return path:match("[^/]+$") or "/"
end

local function join(dir, name)
  return dir:gsub("/+$", "") .. "/" .. name
end

-- Rex limits each picker to 2,000 rows.
local PICK_LIMIT = 2000

-- A remote bookmark is its own picker ID. Local paths still use the original format.
local function remote_id(host, path)
  return assert(rex.json.encode({ host, path }))
end

local function location(id)
  if id:sub(1, 1) == "/" then return nil, id end
  local pair = assert(rex.json.decode(id))
  return pair[1], pair[2]
end

-- Keep the most recently opened folders first. Re-read after the prompts so
-- another picker can add a project while this one is open.
local function projects(file, first, omit)
  local paths, names = { first }, {}
  local input, err = io.open(file, "r")
  if not input then
    if exists(file) then error(err, 0) end
    return paths, names
  end
  for line in input:lines() do
    -- Plain paths are the original format. Keep custom T3 names alongside their paths.
    local path = line
    if line:sub(1, 1) == "{" then
      local entry = assert(rex.json.decode(line))
      path = entry.path
      if entry.host then path = remote_id(entry.host, path) end
      names[path] = entry.title
    elseif line:sub(1, 1) == "[" then
      local host, dir = location(line)
      path = remote_id(host, dir)
    end
    if (path:sub(1, 1) == "/" or path:sub(1, 1) == "[") and path ~= first and path ~= omit then
      paths[#paths + 1] = path
    end
  end
  input:close()
  return paths, names
end

local function save(file, change)
  run({ "mkdir", "-p", file:match("^(.*)/") })
  local paths, names = projects(file, change.first, change.omit)
  if change.add then
    local seen = {}
    for _, path in ipairs(paths) do seen[path] = true end
    for _, path in ipairs(change.add) do
      if not seen[path] then
        paths[#paths + 1] = path
        names[path] = change.titles[path]
        seen[path] = true
      end
    end
  end
  local out = assert(io.open(file .. ".new", "w"))
  for _, path in ipairs(paths) do
    local line = path
    local host, dir = location(path)
    if names[path] and names[path] ~= basename(dir) then
      line = assert(rex.json.encode({ host = host, path = dir, title = names[path] }))
    end
    assert(out:write(line, "\n"))
  end
  assert(out:close())
  assert(os.rename(file .. ".new", file))
end

local function enter_path(dir, remote)
  local path = prompt(rex.ui.input{
    title = remote and ("Project on " .. remote.host) or "Add or create a project",
    placeholder = "Folder name, ~/path or absolute path",
    value = join(dir, ""),
    confirm = "Use folder",
  })
  if not path or path:match("^%s*$") then return end
  if path:find("[\r\n]") then error("Project paths cannot contain line breaks", 0) end
  if path == "~" or path:sub(1, 2) == "~/" then path = (remote and remote.home or os.getenv("HOME")) .. path:sub(2) end
  if path:sub(1, 1) ~= "/" then path = join(dir, path) end
  if remote then return path end
  if not exists(path) then
    local choice = prompt(rex.ui.pick{
      title = "Create project folder?",
      items = {
        { id = "create", title = "Create folder and start thread", subtitle = path, icon = "plus" },
        { id = "cancel", title = "Cancel" },
      },
    })
    if choice ~= "create" then return end
    run({ "mkdir", "-p", path })
  end
  return path
end

local function browse(dir, remote)
  while true do
    local items = {
      { id = "use", title = "Use this folder", subtitle = dir, icon = "folder" },
      { id = "path", title = "New folder or enter path…", icon = "plus" },
    }
    if dir ~= "/" then items[#items + 1] = { id = "up", title = "..", icon = "folder" } end
    local children = {}
    if remote then
      local listing = remote.list(dir)
      if not listing then return end
      dir = listing.path
      for _, entry in ipairs(listing.entries or {}) do
        if entry.name:sub(1, 1) ~= "." then children[#children + 1] = entry.name end
      end
    else
      local listing = run({ "find", "-L", ".", "-mindepth", "1", "-maxdepth", "1",
        "-type", "d", "-print0" }, dir)
      for name in listing:gmatch("%./([^%z]+)%z") do
        if name:sub(1, 1) ~= "." then children[#children + 1] = name end
      end
    end
    table.sort(children)
    for _, name in ipairs(children) do
      if #items == PICK_LIMIT then break end
      items[#items + 1] = { id = join(dir, name), title = name, icon = "folder" }
    end
    local id = prompt(rex.ui.pick{ title = remote and (remote.host .. ": " .. dir) or dir, placeholder = "Filter folders", items = items })
    if not id then return end
    if id == "use" then return dir end
    if id == "path" then return enter_path(dir, remote) end
    dir = id == "up" and (dir:match("^(.+)/[^/]+$") or "/") or id
  end
end

local T3_QUERY = [[SELECT workspace_root AS path, title FROM projection_projects
  WHERE deleted_at IS NULL ORDER BY updated_at DESC]]

local function t3_projects(home)
  local db = join(home, "userdata/statev2.sqlite")
  if not exists(db) then db = join(home, "userdata/state.sqlite") end
  if not exists(db) then error("No T3 Code database in " .. join(home, "userdata"), 0) end

  -- Open read-only, including live WAL updates. A closed WAL database can
  -- lack its sidecars, which some SQLite builds need even for a read.
  local function read(source)
    return run({ "sqlite3", "-init", "/dev/null", "-readonly", "-json", source, T3_QUERY })
  end
  local ok, data = pcall(read, db)
  if not ok then
    if exists(db .. "-wal") then error(data, 0) end
    local uri = db:gsub("%%", "%%25"):gsub("%?", "%%3F"):gsub("#", "%%23")
    data = read("file:" .. uri .. "?immutable=1")
  end
  if data == "" then return {} end
  return assert(rex.json.decode(data))
end

-- Query and check folders on the host in one trip. ASCII JSON survives the
-- terminal transport even for Unicode names and paths containing control bytes.
local REMOTE_T3 = [[
import json, os, sqlite3, sys
from pathlib import Path
home = Path(os.environ.get("T3CODE_HOME") or Path.home() / ".t3")
db = home / "userdata" / "statev2.sqlite"
if not db.exists():
    db = db.with_name("state.sqlite")
if not db.is_file():
    sys.exit("No T3 Code database in " + str(db.parent))
uri = db.absolute().as_uri() + "?mode=ro"
def read(source):
    with sqlite3.connect(source, uri=True) as conn:
        return conn.execute(sys.argv[1]).fetchall()
try:
    rows = read(uri)
except sqlite3.OperationalError:
    if Path(str(db) + "-wal").exists():
        raise
    rows = read(uri + "&immutable=1")
projects = []
for path, title in rows:
    if not path or not path.startswith("/") or path == str(home / "scratch"):
        continue
    available = os.path.isdir(path) and os.access(path, os.X_OK)
    projects.append(dict(path=os.path.realpath(path) if available else path,
                         title=title, available=available))
print("T3_PROJECTS=" + json.dumps(projects))
]]

local function import_t3(file, paths, rows, host)
  local heading = host and ("Import from T3 Code on " .. host) or "Import from T3 Code"
  local seen, items, titles = {}, {}, {}
  for _, path in ipairs(paths) do seen[path] = true end
  for _, row in ipairs(rows) do
    local path = row.path
    if path:sub(1, 1) == "/" and not path:find("[\r\n]") then
      local id = host and remote_id(host, path) or path
      if not seen[id] then
        seen[id] = true
        titles[id] = row.title
        items[#items + 1] = {
          id = id, title = row.title, subtitle = host and (host .. ": " .. path) or path, icon = "folder",
          selected = true, detail = not row.available and "Unavailable" or nil,
        }
        if #items == PICK_LIMIT then break end
      end
    end
  end
  if #items == 0 then
    rex.ui.pick{ title = heading, items = { { id = "ok", title = "No new projects" } } }
    return
  end
  local selected = prompt(rex.ui.pick{
    title = heading, items = items, multiple = true, confirm = "Import selected projects",
  })
  if not selected or #selected == 0 then return end
  save(file, { add = selected, titles = titles })
  local message = #selected == 1 and "Imported 1 project" or "Imported " .. #selected .. " projects"
  rex.ui.pick{ title = message, items = { { id = "ok", title = "Done" } } }
end

local function problem(message)
  -- Rex prepends the plugin filename and line to Lua errors. On mobile
  -- that can fill the entire row, hiding the reason the action failed.
  message = tostring(message):gsub("/[^\n]-%.lua:%d+: ", "", 1)
  rex.ui.pick{ title = "Claudesaurus projects", items = { { id = "ok", title = message } } }
end

local function local_projects()
  local home = os.getenv("T3CODE_HOME") or join(os.getenv("HOME"), ".t3")
  local rows = {}
  for _, row in ipairs(t3_projects(home)) do
    local path = row.path
    if path:sub(1, 1) == "/" and path ~= join(home, "scratch") and not path:find("[\r\n]") then
      local ok, pwd = pcall(run, { "pwd", "-P" }, path)
      if ok then row.path = pwd:gsub("\n$", "") end
      row.available = ok
      rows[#rows + 1] = row
    end
  end
  return rows
end

-- Keep the detached terminal until its output has been read. Always close it
-- before showing a prompt (Rex cannot suspend UI calls inside pcall).
local function detached(remote, command, callback)
  local server, id = remote.server, remote.session_id
  local block = assert(server.call("session.new_block", {
    session_id = id, flavor = SHELL, options = { command = command, exit = { on_completion = false } },
  }))
  local target = { session_id = id, block_id = block.block_id }
  local ok, result = pcall(callback, target)
  assert(server.call("block.close", target))
  if not ok then error(result, 0) end
  return result
end

local function rex_cli(argv)
  local opts = { timeout = 20, env = { REX_SERVER = false, REX_BLOCK = false } }
  local result, err = rex.exec(argv, opts)
  -- The Mac palette runs with launchd's PATH. Only retry a launch failure,
  -- never a nonzero exit from the remote command.
  if not result then
    local bundled = join(os.getenv("HOME"), "Library/Application Support/com.superlogical.rex/"
      .. "RexServer/Versions/Current/Rex Server.app/Contents/MacOS/rex")
    if exists(bundled) then
      argv[1] = bundled
      result, err = rex.exec(argv, opts)
    end
  end
  if not result then error(err, 0) end
  return result
end

-- In a remote pane rex.session targets that host. The CLI runs here on
-- the client, so use its local server for local bookmarks.
local function cli_json(argv)
  local result = rex_cli(argv)
  if not result.ok then error(result.stderr, 0) end
  return assert(rex.json.decode(result.stdout))
end

local function local_call(method, args)
  return cli_json({ "rex", "api", "call", method, args and assert(rex.json.encode(args)) })
end

-- When the phone is connected to a non-home server, use that server's
-- configured hosts. Each CLI call attaches using the session ID itself.
local function cli_server(host)
  local function call(method, args)
    if method == "session.attach" then return true end
    return cli_json({ "rex", "-S", host, "api", "call", method, args and assert(rex.json.encode(args)) })
  end
  local function block_call(_, method, args)
    local params = {}
    for key, value in pairs(args) do
      if key ~= "session_id" and key ~= "block_id" then params[key] = value end
    end
    return cli_json({ "rex", "-S", host, "block", "call", "-s", args.session_id,
      "-b", args.block_id, method, assert(rex.json.encode(params)) })
  end
  return { call = call, block = { call = block_call } }
end

local function project_window(call, name, options)
  -- Keep the project name within Rex's limit without splitting a UTF-8 character.
  name = name:gsub("[\r\n]", " "):gsub("^%s+", ""):gsub("%s+$", "")
  if name == "" then name = basename(options.cwd) end
  local count = 0
  for pos in name:gmatch("()[%z\1-\127\194-\244][\128-\191]*") do
    count = count + 1
    if count == 129 then name = name:sub(1, pos - 1) break end
  end
  local window = {
    window_label = name,
    layout = { block = { flavor = SHELL, label = "Claudesaurus", options = options } },
  }
  for _, session in ipairs(assert(call("session.list")).sessions or {}) do
    if session.label == name then
      local id = session.session_id
      -- The CLI attaches automatically. Lua connections must attach explicitly.
      if call ~= local_call then assert(call("session.attach", { session_id = id })) end
      window.session_id, window.focus = id, true
      local opened = assert(call("session.new_window", window))
      return { session_id = id, window_id = opened.window_id }
    end
  end
  local created = assert(call("session.create", { label = name, initial_windows = { window } }))
  return { session_id = created.session_id, window_id = created.initial_windows[1].window_id }
end

-- session.select resolves IDs on the receiving server. Match the invoking
-- app's connection there, never an arbitrary client on the other machine.
local function select_window(ctx, call, target)
  local filter = { kinds = { "app" } }
  local source
  -- The palette client ID belongs to the local app even in a remote tab.
  local source_call = ctx.server and local_call or rex.call
  for _, client in ipairs(assert(source_call("client.list", filter)).clients or {}) do
    if client.client_id == ctx.client_id then source = client.info end
  end
  if not source or not source.label or source.label == "" then return end
  local id
  for _, client in ipairs(assert(call("client.list", filter)).clients or {}) do
    if client.connection_state == "connected" and client.info.label == source.label
      and client.info.platform == source.platform then
      if id then return end
      id = client.client_id
    end
  end
  if id then
    return assert(call("client.perform", {
      client_id = id, action = "session.select", args = target, timeout_ms = 3000,
    }))
  end
end

local function focus_created(ctx, call, target)
  local ok, result = pcall(select_window, ctx, call, target)
  if not ok or not result then
    problem("Thread opened. Select its tab in the Rex sidebar." .. (ok and "" or (" " .. tostring(result))))
  end
end

local function start_thread(ctx, file, call, id, name, options)
  local ok, target = pcall(project_window, call, name, options)
  if not ok then return problem(target) end
  save(file, { first = id })
  if target.session_id ~= ctx.session_id then
    if call == rex.call then
      rex.client.queue("session.select", target)
    else
      focus_created(ctx, call, target)
    end
  end
end

local function remote_run(remote, command)
  return detached(remote, command, function(target)
    local wait = rex_cli({ "rex", "-S", remote.host, "wait", "-s", target.session_id,
      target.block_id, "--for", "12s" })
    local output = assert(remote.server.block.call(TERMINAL, "format", {
      session_id = target.session_id, block_id = target.block_id, trim = true, unwrap = true,
    })).content
    if not wait.ok then
      error(wait.stderr ~= "" and wait.stderr or output:match("([^\n]+)%s*$") or "Remote command failed", 0)
    end
    return output
  end)
end

local function remote_projects(remote)
  local output = remote_run(remote, { "python3", "-c", REMOTE_T3, T3_QUERY })
  local data = assert(output:match("T3_PROJECTS=(%[.*%])%s*$"), "Incomplete T3 Code project list")
  return assert(rex.json.decode(data))
end

-- rex.exec runs on the client. Use a terminal on the selected server for
-- directory reads, even when that machine has no open windows yet.
local function connect(host, session_id, block_id)
  local server = session_id and rex or rex.server(host)
  -- Directory reads and imports need a detached block, but the project name
  -- is only known after browsing. Borrow a session or use a temporary empty one.
  if not session_id then
    local result, err = server.call("session.list")
    if not result and tostring(err):find("only for its home server", 1, true) then
      server = cli_server(host)
      result = server.call("session.list")
    end
    local sessions = assert(result, err).sessions or {}
    session_id = sessions[1] and sessions[1].session_id
  end
  local created = not session_id
  if created then session_id = assert(server.call("session.create")).session_id end
  if server ~= rex then
    assert(server.call("session.attach", { session_id = session_id }))
  end
  local remote = { host = host, server = server, session_id = session_id, created = created }
  local function read(path)
    if block_id then
      local result = server.block.call(TERMINAL, "list_dir", {
        session_id = session_id, block_id = block_id, path = path,
      })
      if result then return result end
    end
    return detached(remote, { "sleep", "30" }, function(target)
      return assert(server.block.call(TERMINAL, "list_dir", {
        session_id = session_id, block_id = target.block_id, path = path,
      }))
    end)
  end
  -- Browsing starts at home and ends with "Use this folder". Reuse that listing.
  local last
  local function list(path, allow_missing)
    if last and last.path == path then return last end
    local ok, result = pcall(read, path)
    if not ok then problem(host .. ": " .. tostring(result)) return end
    if result.status == "ok" then last = result return result end
    if allow_missing and result.status == "missing" then return result end
    problem(host .. ": " .. path .. " (" .. result.status .. ")")
  end
  remote.list = list
  return remote
end

local function choose_remote(remote, path, mode)
  if mode then
    local home = remote.list("~")
    if not home then return end
    remote.home = home.path
    if path == "~" then path = remote.home end
    if mode == "new" then path = enter_path(path or remote.home, remote)
    else path = browse(path or remote.home, remote) end
  end
  if not path then return end
  local dir = remote.list(path, mode ~= nil)
  if not dir then return end
  if dir.status == "missing" then
    local choice = prompt(rex.ui.pick{
      title = "Create project on " .. remote.host .. "?",
      items = {
        { id = "create", title = "Create folder and start thread", subtitle = dir.path, icon = "plus" },
        { id = "cancel", title = "Cancel" },
      },
    })
    if choice ~= "create" then return end
    local ok, err = pcall(remote_run, remote, { "mkdir", "-p", dir.path })
    if not ok then problem(remote.host .. ": " .. tostring(err)) return end
  end
  return dir.path
end

local function remote_thread(ctx, file, host, path, mode)
  local active = ctx.server == host and ctx.session_id
  local ok, remote = pcall(connect, host, active, active and ctx.block_id)
  if not ok then problem(host .. ": " .. tostring(remote)) return end
  local paths, names = projects(file)
  local dir, rows
  if mode == "import" then
    ok, rows = pcall(remote_projects, remote)
  else
    dir = choose_remote(remote, path, mode)
  end
  if remote.created then
    local view = remote.server.call("session.view", { session_id = remote.session_id })
    if view and view.revision == 0 and not view.active_window_id then
      remote.server.call("session.destroy", { session_id = remote.session_id })
    end
  end
  if not ok then return problem(host .. ": " .. tostring(rows)) end
  if rows then return import_t3(file, paths, rows, host) end
  if not dir then return end
  local id = remote_id(host, dir)
  start_thread(ctx, file, remote.server.call, id, names[id] or basename(dir),
    { command = { "claudesaurus" }, cwd = dir })
end

local function choose_host(title)
  local labels = rex.servers and rex.servers() or {}
  if #labels == 0 then return "" end
  local items = { { id = "local", title = "This machine", icon = "terminal" } }
  for _, label in ipairs(labels) do
    items[#items + 1] = { id = "host:" .. label, title = label, icon = "terminal" }
  end
  local id = prompt(rex.ui.pick{ title = title, items = items })
  if id == "local" then return "" end
  if id then return id:sub(6) end
end

local function machine_label(host)
  return host and ("Remote · " .. host) or "Local"
end

local function project_thread(ctx, command, file)
  local current = cwd(ctx)
  local host = ctx.server
  if host == "" then host = nil end
  if not current or current == "" then current = host and "~" or os.getenv("HOME") end
  local listed = false
  local items, saved = {}, {}
  local paths, names = projects(file)
  for _, path in ipairs(paths) do
    if #saved == PICK_LIMIT - 5 then break end
    local machine, dir = location(path)
    local item = { id = path, title = (names[path] or basename(dir)) .. "  ·  " .. machine_label(machine),
      subtitle = dir, icon = "folder" }
    if host == machine and current == dir then
      listed = true
      item.detail = "Current"
    end
    saved[#saved + 1] = item
    items[#items + 1] = item
  end
  if not listed then
    items[#items + 1] = { id = "current", title = "Use current folder  ·  " .. machine_label(host), subtitle = current, icon = "terminal" }
  end
  items[#items + 1] = { id = "add", title = "Add project…", subtitle = "Browse folders", icon = "folder" }
  items[#items + 1] = { id = "new", title = "New project…", subtitle = "Create or enter a folder path", icon = "plus" }
  items[#items + 1] = { id = "import", title = "Import from T3 Code…", icon = "database" }
  if #saved > 0 then
    items[#items + 1] = { id = "remove", title = "Forget project…", subtitle = "Keep files on disk" }
  end
  local path = prompt(rex.ui.pick{
    title = "New Claudesaurus thread in…", placeholder = "Filter by project or machine", items = items,
  })
  if not path then return end
  local prompts = { import = "Import from T3 Code on…", new = "New project on…", add = "Browse folders on…" }
  if prompts[path] then
    local selected = host or choose_host(prompts[path])
    if not selected then return end
    if selected ~= "" then
      return remote_thread(ctx, file, selected, host and current or nil, path)
    end
    if path == "import" then
      local ok, rows = pcall(local_projects)
      if not ok then return problem(rows) end
      return import_t3(file, paths, rows)
    end
  end
  if path == "remove" then
    local omitted = prompt(rex.ui.pick{ title = "Forget project without deleting files", items = saved })
    if omitted then save(file, { omit = omitted }) end
    return
  end
  if path:sub(1, 1) == "[" then
    local machine, dir = location(path)
    return remote_thread(ctx, file, machine, dir)
  end
  if host and path == "current" then return remote_thread(ctx, file, host, current) end
  if path == "current" then path = current
  elseif path == "add" then path = browse(current)
  elseif path == "new" then path = enter_path(current) end
  if not path then return end

  -- Resolve symlinks and reject stale projects before opening a terminal.
  local ok, pwd = pcall(run, { "pwd", "-P" }, path)
  if not ok then
    problem(pwd)
    return
  end
  local dir = pwd:gsub("\n$", "")
  if dir:find("[\r\n]") then error("Project paths cannot contain line breaks", 0) end
  start_thread(ctx, file, host and local_call or rex.call, dir, names[dir] or basename(dir),
    { command = command, cwd = dir })
end

function M.setup(opts)
  local command = (opts or {}).command or { "claudesaurus" }
  local state_home = os.getenv("XDG_STATE_HOME")
  if state_home and state_home:sub(1, 1) ~= "/" then state_home = nil end
  if rex and rex.action then
    if rex.ui then
      rex.action{
        name = "claudesaurus_new_thread_in_project",
        title = "Claudesaurus: New Thread in Project…",
        description = "Choose or create a project and start a fresh chat in a new tab",
        category = "Claudesaurus",
        keywords = "project folder directory add create open new thread tab import t3 code remote host",
        run = function(ctx)
          local state = state_home or (os.getenv("HOME") .. "/.local/state")
          -- Rex cannot suspend a UI prompt across pcall. Protect only non-UI operations.
          project_thread(ctx, command, state .. "/claudesaurus/projects")
        end,
      }
    end
    rex.action{
      name = "claudesaurus_split_horizontal",
      title = "Claudesaurus: Open in Horizontal Split",
      description = "Open Claudesaurus in a new pane to the right, in this pane's folder",
      category = "Claudesaurus",
      keywords = "claude chat split right beside side by side",
      run = function(ctx) open(ctx, command, "horizontal") end,
    }
    rex.action{
      name = "claudesaurus_split_vertical",
      title = "Claudesaurus: Open in Vertical Split",
      description = "Open Claudesaurus in a new pane below, in this pane's folder",
      category = "Claudesaurus",
      keywords = "claude chat split below under stacked",
      run = function(ctx) open(ctx, command, "vertical") end,
    }
  end
  if rex and rex.set and rex.match and rex.match.under then
    local resume_dir = (state_home or "~/.local/state") .. "/claudesaurus/resume"
    local resume_command = {}
    for i, part in ipairs(command) do
      resume_command[i] = part
    end
    resume_command[#resume_command + 1] = "--resume-file"
    resume_command[#resume_command + 1] = rex.match.under(resume_dir)
    rex.set("resume.trust.claudesaurus", { command = resume_command })
  end
end

return M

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
    if names[path] and names[path] ~= basename(path) then
      line = assert(rex.json.encode({ path = path, title = names[path] }))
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

local function t3_projects(home)
  local db = join(home, "userdata/statev2.sqlite")
  if not exists(db) then db = join(home, "userdata/state.sqlite") end
  if not exists(db) then error("No T3 Code database in " .. join(home, "userdata"), 0) end

  -- Open read-only, including live WAL updates. A closed WAL database can
  -- lack its sidecars, which some SQLite builds need even for a read.
  local query = [[SELECT workspace_root AS path, title FROM projection_projects
    WHERE deleted_at IS NULL ORDER BY updated_at DESC]]
  local function read(source)
    return run({ "sqlite3", "-init", "/dev/null", "-readonly", "-json", source, query })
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

local function import_t3(file, paths)
  local home = os.getenv("T3CODE_HOME") or join(os.getenv("HOME"), ".t3")
  local seen, items, titles = {}, {}, {}
  for _, path in ipairs(paths) do seen[path] = true end
  for _, row in ipairs(t3_projects(home)) do
    local path = row.path
    if path:sub(1, 1) == "/" and path ~= join(home, "scratch") and not path:find("[\r\n]") then
      local ok, pwd = pcall(run, { "pwd", "-P" }, path)
      if ok then path = pwd:gsub("\n$", "") end
      if not seen[path] and not path:find("[\r\n]") then
        seen[path] = true
        titles[path] = row.title
        items[#items + 1] = {
          id = path, title = row.title, subtitle = path, icon = "folder",
          selected = true, detail = not ok and "Unavailable" or nil,
        }
      end
    end
  end
  if #items == 0 then
    rex.ui.pick{ title = "Import from T3 Code", items = { { id = "ok", title = "No new projects" } } }
    return
  end
  local selected = prompt(rex.ui.pick{
    title = "Import from T3 Code", items = items, multiple = true, confirm = "Import selected projects",
  })
  if not selected or #selected == 0 then return end
  save(file, { add = selected, titles = titles })
  local message = #selected == 1 and "Imported 1 project" or "Imported " .. #selected .. " projects"
  rex.ui.pick{ title = message, items = { { id = "ok", title = "Done" } } }
end

local function problem(message)
  rex.ui.pick{ title = "Claudesaurus projects", items = { { id = "ok", title = tostring(message) } } }
end

-- rex.exec runs on the client. Use a terminal on the selected server for
-- directory reads, even when that machine has no open windows yet.
local function connect(host, session_id, block_id)
  local server = session_id and rex or rex.server(host)
  if not session_id then
    for _, session in ipairs(assert(server.call("session.list")).sessions or {}) do
      if session.label == "Claudesaurus" then session_id = session.session_id break end
    end
  end
  local created = not session_id
  if created then
    session_id = assert(server.call("session.create", { label = "Claudesaurus" })).session_id
  end
  if server ~= rex then
    assert(server.call("session.attach", { session_id = session_id }))
  end
  local function read(path)
    if block_id then
      local result = server.block.call(TERMINAL, "list_dir", {
        session_id = session_id, block_id = block_id, path = path,
      })
      if result then return result end
    end
    local block = assert(server.call("session.new_block", {
      session_id = session_id, flavor = SHELL, options = { command = { "sleep", "30" } },
    }))
    local target = { session_id = session_id, block_id = block.block_id }
    local ok, result, err = pcall(server.block.call, TERMINAL, "list_dir", {
      session_id = session_id, block_id = block.block_id, path = path,
    })
    assert(server.call("block.close", target))
    if not ok then error(result, 0) end
    return assert(result, err)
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
  return { host = host, server = server, session_id = session_id, list = list, created = created }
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
  local options = { command = { "claudesaurus" }, cwd = dir.path }
  if dir.status == "missing" then
    local choice = prompt(rex.ui.pick{
      title = "Create project on " .. remote.host .. "?",
      items = {
        { id = "create", title = "Create folder and start thread", subtitle = dir.path, icon = "plus" },
        { id = "cancel", title = "Cancel" },
      },
    })
    if choice ~= "create" then return end
    options = { command = { "sh", "-c", 'mkdir -p "$1" && cd "$1" && exec claudesaurus', "sh", dir.path } }
  end
  local name = basename(dir.path)
  local window, err = remote.server.session.new_window{
    session_id = remote.session_id, window_label = #name <= 128 and name or "Claudesaurus",
    focus = true, layout = { block = { flavor = SHELL, label = "Claudesaurus", options = options } },
  }
  if not window then problem(err) return end
  return dir.path, window.window_id
end

local function remote_thread(ctx, file, host, path, mode)
  local active = ctx.server == host and ctx.session_id
  local ok, remote = pcall(connect, host, active, active and ctx.block_id)
  if not ok then problem(host .. ": " .. tostring(remote)) return end
  local dir, window = choose_remote(remote, path, mode)
  if not dir then
    if remote.created then
      local view = remote.server.call("session.view", { session_id = remote.session_id })
      if view and view.revision == 0 and not view.active_window_id then
        remote.server.call("session.destroy", { session_id = remote.session_id })
      end
    end
    return
  end
  save(file, { first = remote_id(host, dir) })
  if not active then
    rex.client.queue("session.select", { session_id = remote.session_id, window_id = window })
  end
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
    if #saved == PICK_LIMIT - 6 then break end
    local machine, dir = location(path)
    local item = { id = path, title = names[path] or basename(dir),
      subtitle = machine and (machine .. ": " .. dir) or dir, icon = "folder" }
    if host == machine and current == dir then
      listed = true
      item.detail = "Current"
    end
    saved[#saved + 1] = item
    if not host or machine then items[#items + 1] = item end
  end
  if not listed then
    items[#items + 1] = { id = "current", title = "Use current folder", subtitle = current, icon = "terminal" }
  end
  items[#items + 1] = { id = "add", title = "Add project…", subtitle = "Browse folders", icon = "folder" }
  items[#items + 1] = { id = "new", title = "New project…", subtitle = "Create or enter a folder path", icon = "plus" }
  if rex.servers then
    items[#items + 1] = { id = "remote", title = "Remote project…", subtitle = "Browse a Rex host", icon = "terminal" }
  end
  if not host then
    items[#items + 1] = { id = "import", title = "Import from T3 Code…", icon = "database" }
  end
  if #saved > 0 then
    items[#items + 1] = { id = "remove", title = "Forget project…", subtitle = "Keep files on disk" }
  end
  local path = prompt(rex.ui.pick{
    title = host and ("New thread on " .. host) or "New Claudesaurus thread in…", placeholder = "Filter projects", items = items,
  })
  if path == "import" then return import_t3(file, paths) end
  if path == "remove" then
    local omitted = prompt(rex.ui.pick{ title = "Forget project without deleting files", items = saved })
    if omitted then save(file, { omit = omitted }) end
    return
  end
  if not path then return end
  if path == "remote" then
    local hosts = {}
    for _, label in ipairs(rex.servers()) do
      hosts[#hosts + 1] = { id = label, title = label, icon = "terminal" }
    end
    if #hosts == 0 then problem("Add a host in Rex first") return end
    local selected = prompt(rex.ui.pick{ title = "Choose a Rex host", items = hosts })
    if selected then remote_thread(ctx, file, selected, nil, "add") end
    return
  end
  if path:sub(1, 1) == "[" then
    local machine, dir = location(path)
    return remote_thread(ctx, file, machine, dir)
  end
  if host then
    return remote_thread(ctx, file, host, current, path ~= "current" and path or nil)
  end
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
  local options = { command = command, cwd = dir }
  local name = names[dir] or basename(dir)
  local _, err = rex.session.new_window{
    window_label = #name <= 128 and name or "Claudesaurus",
    focus = true,
    layout = { block = { flavor = SHELL, label = "Claudesaurus", options = options } },
  }
  if err then error(err, 0) end
  save(file, { first = dir })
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

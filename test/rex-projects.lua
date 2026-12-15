-- rex do -s SESSION test/rex-projects.lua plugin="$PWD/rex/claudesaurus.lua"
-- Use Rex's Lua and filesystem, scripting only the user choices and tab creation.
local root = assert(rex.exec({ "mktemp", "-d" })).stdout:gsub("\n$", "")
assert(root:sub(1, 1) == "/")
root = assert(rex.exec({ "pwd", "-P" }, { cwd = root })).stdout:gsub("\n$", "")
local project = root .. "/My Project"
local state = root .. "/claudesaurus/projects"
local getenv = os.getenv
os.getenv = function(key)
  if key == "XDG_STATE_HOME" or key == "T3CODE_HOME" then return root end
  return getenv(key)
end
rex.servers = function() return {} end
local action, window, choices, problem
local remote_import = false
local menu
rex.action = function(a)
  if a.name == "claudesaurus_new_thread_in_project" then action = a.run end
end
rex.set = nil
rex.block.call = function() return { foreground = { cwd = root } } end
local sessions = { { session_id = "original", label = "Claudesaurus" } }
local focused
rex.client.queue = function(action, target)
  assert(action == "session.select")
  focused = target
end
local function local_api(method, args)
  if method == "session.list" then return { sessions = sessions } end
  if method == "session.create" then
    window = args.initial_windows[1]
    assert(window.window_label == args.label)
    local id = "local-" .. (#sessions + 1)
    sessions[#sessions + 1] = { session_id = id, label = args.label }
    return { session_id = id, initial_windows = { { window_id = "first" } } }
  end
  if method == "session.attach" then return {} end
  assert(method == "session.new_window")
  window = args
  return { window_id = "next" }
end
rex.call = local_api
rex.ui.input = function() return table.remove(choices, 1) end
-- Like the Mac client, reject prompts inside protected calls.
local protected = false
local original_pcall = pcall
pcall = function(...)
  local previous = protected
  protected = true
  local ok, value = original_pcall(...)
  protected = previous
  return ok, value
end
rex.ui.pick = function(options)
  assert(not protected, "Rex cannot prompt inside pcall")
  if options.title == "Claudesaurus projects" then
    problem = options.items[1].title
    return "ok"
  end
  if options.title == "New Claudesaurus thread in…" then
    menu = {}
    for _, item in ipairs(options.items) do menu[item.id] = item end
    assert(not menu.remote)
  end
  local choice = table.remove(choices, 1)
  if not choice then return nil, "cancelled" end
  if options.multiple then
    if remote_import then
      assert(#options.items == 2)
      local item = options.items[1]
      assert(item.id == rex.json.encode({ "studio", project }))
      assert(item.selected and item.title == "Custom title" and not item.detail)
      assert(item.subtitle == "studio: " .. project)
      return choice
    end
    assert(#options.items == 1 and options.items[1].selected)
    assert(options.items[1].id == project and options.items[1].title == "Custom title")
    return choice
  end
  for _, item in ipairs(options.items) do
    if item.id == choice then return choice end
  end
  error("Unexpected choice " .. choice .. " in " .. options.title)
end
dofile(rex.args.plugin).setup({ command = { "/bin/chat" } })

local function select_project(...)
  choices, window, problem = { ... }, nil, nil
  action({ block_id = "anchor", client_id = "source" })
  assert(#choices == 0, "unused choices")
end

local function saved()
  local f = assert(io.open(state))
  local data = f:read("*a")
  f:close()
  return data
end

select_project()
assert(not window)
select_project("new", "My Project", "cancel")
assert(not window and not rex.exec({ "test", "-e", project }).ok)
select_project("new", "My Project", "create")
assert(window.window_label == "My Project" and sessions[2].label == "My Project")
assert(focused.session_id == "local-2" and focused.window_id == "first")
local options = window.layout.block.options
assert(options.cwd == project and table.concat(options.command, " ") == "/bin/chat")
assert(saved() == project .. "\n")
select_project("add", project, "use")
assert(#sessions == 2 and window.focus and window.session_id == "local-2")
assert(focused.window_id == "next")
assert(window and saved() == project .. "\n")
select_project("current")
assert(#sessions == 3 and sessions[1].label == "Claudesaurus" and focused.session_id == "local-3")
assert(window and saved() == root .. "\n" .. project .. "\n")
select_project(project)
assert(window and saved() == project .. "\n" .. root .. "\n")
select_project("new", project .. "/.")
assert(window and saved() == project .. "\n" .. root .. "\n")
assert(rex.exec({ "rmdir", project }).ok)
select_project(project)
assert(problem and not window and not rex.exec({ "test", "-e", project }).ok)
assert(rex.exec({ "mkdir", project }).ok)
select_project("remove", project)
assert(not window and saved() == root .. "\n")
assert(rex.exec({ "rmdir", project }).ok)
-- Import only new folders. Keep the custom name when opening the imported project.
local db = root .. "/userdata/state.sqlite"
assert(rex.exec({ "mkdir", root .. "/userdata", project }).ok)
local sql = [[CREATE TABLE projection_projects(workspace_root, title, deleted_at, updated_at);
  INSERT INTO projection_projects VALUES
    ('%s', 'Already saved', NULL, 1),
    ('%s', 'Custom title', NULL, 2),
    ('%s/.', 'Duplicate', NULL, 1),
    ('%s/scratch', 'No project', NULL, 1),
    ('%s/deleted', 'Deleted', 1, 1);]]
assert(rex.exec({ "sqlite3", "-init", "/dev/null", db,
  sql:format(root, project, project, root, root) }).ok)
select_project("import")
assert(not problem and saved() == root .. "\n")
select_project("import", { project }, "ok")
assert(not window and not problem and saved():find("Custom title"))
select_project(project)
assert(window.window_label == "Custom title" and window.layout.block.options.cwd == project)
local before = saved()
select_project("import", "ok")
assert(not problem and not window and saved() == before)
-- The same path on two machines represents two distinct projects.
local session, selected, missing, command, output, fail
local function client_call(method, args, machine)
  if method == "client.list" then
    return { clients = { { client_id = machine, connection_state = "connected",
      info = { label = "My Mac", platform = "macos" } } } }
  end
  assert(method == "client.perform" and args.client_id == machine)
  assert(args.action == "session.select" and args.args.window_id == "chat")
  selected = args.args.session_id
  return { performed_by = machine }
end
rex.call = function(method, args)
  if method:match("^client%.") then return client_call(method, args, "source") end
  return local_api(method, args)
end
local exec = rex.exec
local new_dir = root .. "/New $folder 'test'"
rex.exec = function(argv, opts)
  if argv[1] == "rex" then return nil, "rex: executable file not found in PATH" end
  local bundled = os.getenv("HOME") .. "/Library/Application Support/com.superlogical.rex/"
    .. "RexServer/Versions/Current/Rex Server.app/Contents/MacOS/rex"
  if argv[1] == "test" and argv[3] == bundled then return { ok = true } end
  if argv[1] ~= bundled then return exec(argv, opts) end
  if argv[2] == "api" then
    assert(opts.env.REX_SERVER == false and opts.env.REX_BLOCK == false)
    if argv[4]:match("^client%.") then
      return { ok = true, stdout = rex.json.encode(client_call(argv[4], rex.json.decode(argv[5]), "local")) }
    end
    if argv[4] == "session.list" then
      return { ok = true, stdout = '{"sessions":[{"session_id":"local","label":"Custom title"}]}' }
    end
    assert(argv[4] == "session.new_window")
    window = rex.json.decode(argv[5])
    assert(window.session_id == "local")
    return { ok = true, stdout = '{"window_id":"chat"}' }
  end
  assert(argv[2] == "-S" and argv[3] == "studio" and argv[4] == "wait")
  assert(argv[6] == "remote" and argv[7] == "reader")
  if fail then
    output = "Permission denied"
    return { ok = false, stderr = "" }
  end
  if command[1] == "python3" then
    local r = assert(exec(command, { env = { T3CODE_HOME = root } }))
    assert(r.ok, r.stderr)
    output = r.stdout
  else
    assert(command[1] == "mkdir" and command[2] == "-p" and command[3] == new_dir)
    output = ""
  end
  return { ok = true }
end
rex.servers = function() return { "studio" } end
local function list(_, method, args)
  if method == "format" then return { content = output } end
  assert(method == "list_dir" and args.session_id == "remote")
  local path = args.path == "~" and root or args.path
  return { path = path, status = (missing or path == new_dir) and "missing" or "ok",
    entries = { { name = "My Project" } } }
end
rex.server = function(host)
  assert(host == "studio")
  return {
    call = function(method, args)
      if method:match("^client%.") then return client_call(method, args, "remote") end
      if method == "session.list" then return { sessions = { session } } end
      if method == "session.create" then
        session = { session_id = "remote", label = args and args.label }
        if args and args.initial_windows then
          window = args.initial_windows[1]
          assert(window.window_label == session.label)
          return { session_id = "remote", initial_windows = { { window_id = "chat" } } }
        end
        return session
      end
      assert(args.session_id == "remote")
      if method == "session.new_window" then
        assert(session.label == args.window_label)
        window = args
        return { window_id = "chat" }
      end
      if method == "session.view" then return { revision = 0 } end
      if method == "session.destroy" then session = nil end
      if method == "session.new_block" then
        command = args.options.command
        return { block_id = "reader" }
      end
      return {}
    end,
    block = { call = list },
  }
end
select_project("add", "host:studio")
assert(not session and not window and saved() == before)
select_project("add", "host:studio", project, "use")
local remote = rex.json.encode({ "studio", project })
assert(selected == "remote" and session.label == "My Project" and window.window_label == "My Project")
assert(window.layout.block.options.command[1] == "claudesaurus")
assert(window.layout.block.options.cwd == project and saved() == remote .. "\n" .. before)
select_project(remote)
assert(window.session_id == "remote" and window.focus and saved() == remote .. "\n" .. before)
-- A phone only shows the first few words of the picker row.
local working_server = rex.server
rex.server = function()
  return { call = function() return nil, "Host unavailable" end }
end
select_project(remote)
assert(problem == "studio: Host unavailable", problem)
-- A mobile client on a non-home server cannot proxy calls to another host.
rex.server = function()
  return { call = function(method)
    assert(method == "session.list")
    return nil, "session.list: this app makes calls to other servers only for its home server."
  end }
end
local before_mobile = rex.exec
local cli_target = working_server("studio")
rex.exec = function(argv, opts)
  if argv[1] ~= "rex" or argv[2] ~= "-S" then return before_mobile(argv, opts) end
  assert(argv[3] == "studio" and argv[5] == "call")
  local result
  if argv[4] == "block" then
    assert(argv[6] == "-s" and argv[7] == "remote" and argv[8] == "-b" and argv[9] == "reader")
    local args = rex.json.decode(argv[11])
    assert(not args.session_id and not args.block_id)
    args.session_id = argv[7]
    result = list(nil, argv[10], args)
  else
    assert(argv[4] == "api" and argv[6] ~= "session.attach")
    result = cli_target.call(argv[6], argv[7] and rex.json.decode(argv[7]))
  end
  return { ok = true, stdout = rex.json.encode(result) }
end
selected = nil
select_project(remote)
assert(not problem, problem)
assert(window.session_id == "remote" and window.layout.block.options.cwd == project)
assert(selected == "remote")
rex.exec = before_mobile
rex.server = working_server
missing = true
select_project(remote)
assert(problem and not window)
missing = false
select_project("remove", remote)
assert(saved() == before)
-- Run the actual remote reader against the fixture, including duplicate aliases,
-- deleted rows and scratch. Local bookmarks must not hide remote imports.
remote_import = true
select_project("import", "host:studio")
assert(not window and not problem and saved() == before)
select_project("import", "host:studio", { remote }, "ok")
assert(not window and not problem)
select_project(remote)
assert(session.label == "Custom title" and window.window_label == "Custom title")
select_project("remove", remote)
assert(saved() == before)
select_project("new", "host:studio", new_dir, "cancel")
assert(not window and saved() == before)
fail = true
select_project("new", "host:studio", new_dir, "create")
assert(problem:find("Permission denied") and not window and saved() == before)
select_project("import", "host:studio")
assert(problem:find("Permission denied") and not window and saved() == before)
fail = false
select_project("new", "host:studio", "~/New $folder 'test'", "create")
assert(window.layout.block.options.cwd == new_dir)
assert(window.layout.block.options.command[1] == "claudesaurus")
assert(not exec({ "test", "-e", new_dir }).ok)
select_project("remove", rex.json.encode({ "studio", new_dir }))
assert(saved() == before)
selected = nil

local local_call = rex.block.call
rex.block.call = function(name, method, args)
  if method == "list_dir" then return list(name, method, args) end
  return local_call(name, method, args)
end
choices = { "current" }
action({ server = "studio", session_id = "remote", block_id = "anchor" })
assert(window.layout.block.options.cwd == root and focused.session_id == "local-3")
assert(saved() == rex.json.encode({ "studio", root }) .. "\n" .. before)
local context = { client_id = "local", server = "studio", session_id = "remote", block_id = "anchor" }
choices = { project }
action(context)
assert(menu[project].title == "Custom title  ·  Local")
local active = menu[rex.json.encode({ "studio", root })]
assert(active.title:find("Remote · studio") and active.detail == "Current")
assert(menu[root].title:find("Local") and not menu[root].detail)
assert(selected == "local" and window.layout.block.options.cwd == project)
assert(window.window_label == "Custom title")
assert(os.remove(db))
assert(rex.exec({ "rmdir", root .. "/userdata", project }).ok)
assert(os.remove(state))
assert(rex.exec({ "rmdir", root .. "/claudesaurus", root }).ok)
return "passed"

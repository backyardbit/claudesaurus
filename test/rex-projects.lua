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
local action, window, choices, problem
rex.action = function(a)
  if a.name == "claudesaurus_new_thread_in_project" then action = a.run end
end
rex.set = nil
rex.block.call = function() return { foreground = { cwd = root } } end
rex.session.new_window = function(options) window = options end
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
  local choice = table.remove(choices, 1)
  if not choice then return nil, "cancelled" end
  if options.multiple then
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
  action({ block_id = "anchor" })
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
assert(window.focus and window.window_label == "My Project")
local options = window.layout.block.options
assert(options.cwd == project and table.concat(options.command, " ") == "/bin/chat")
assert(saved() == project .. "\n")
select_project("add", project, "use")
assert(window and saved() == project .. "\n")
select_project("current")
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
assert(os.remove(db))
assert(rex.exec({ "rmdir", root .. "/userdata", project }).ok)
assert(os.remove(state))
assert(rex.exec({ "rmdir", root .. "/claudesaurus", root }).ok)
return "passed"

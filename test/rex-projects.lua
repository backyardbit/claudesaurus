-- rex do -s SESSION test/rex-projects.lua plugin="$PWD/rex/claudesaurus.lua"
-- Use Rex's Lua and filesystem, scripting only the user choices and tab creation.
local root = assert(rex.exec({ "mktemp", "-d" })).stdout:gsub("\n$", "")
assert(root:sub(1, 1) == "/")
root = assert(rex.exec({ "pwd", "-P" }, { cwd = root })).stdout:gsub("\n$", "")
local project = root .. "/My Project"
local state = root .. "/claudesaurus/projects"
local getenv = os.getenv
os.getenv = function(key)
  if key == "XDG_STATE_HOME" then return root end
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
rex.ui.pick = function(options)
  if options.title == "Claudesaurus projects" then
    problem = options.items[1].title
    return "ok"
  end
  local choice = table.remove(choices, 1)
  if not choice then return nil, "cancelled" end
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
assert(os.remove(state))
assert(rex.exec({ "rmdir", root .. "/claudesaurus", root }).ok)
return "passed"

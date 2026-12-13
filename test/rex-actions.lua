-- Run from the checkout with luajit test/rex-actions.lua.
local actions = {}
local split
rex = {
  action = function(action) actions[action.name] = action.run end,
  block = {
    call = function(_, method, args)
      assert(args.block_id == "anchor")
      if method == "process" then return { foreground = { cwd = "/work/chat" } } end
    end,
  },
  session = { new_split = function(options) split = options end },
}

dofile("rex/claudesaurus.lua").setup({ command = { "/bin/chat" } })
for _, direction in ipairs({ "horizontal", "vertical" }) do
  split = nil
  actions["claudesaurus_split_" .. direction]({ block_id = "anchor" })
  assert(split.anchor_id == "anchor" and split.direction == direction)
  assert(split.side == "after" and split.focus)
  local block = split.layout.block
  assert(block.label == nil, "Rex must expose the terminal title to Accessibility")
  assert(block.options.cwd == "/work/chat")
  assert(table.concat(block.options.command, " ") == "/bin/chat --here")
end

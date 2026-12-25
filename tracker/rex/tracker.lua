-- ! ~/.config/rex/tracker.lua is a link to this file, and the binary is built one folder above it.
local binary = rex.fs.realpath(rex.fs.script_dir() .. "/tracker.lua"):match("^(.*)/rex/[^/]*$") .. "/rextracker"
local blocks, waiting, styles = {}, {}, {}
local helper, starting, partial = nil, false, ""

-- ! The helper draws for a dark theme. These are the same colours for a light one.
local light = {
  ["#f0f0f0"] = "#1c1c1c",
  ["#8a8a8a"] = "#666666",
  ["#4a4a4a"] = "#a0a0a0",
  ["#34d058"] = "#14762f",
  ["#7fb2ff"] = "#0a55c4",
  ["#ffa657"] = "#a04900",
  ["#2c3e5c"] = "#cfe0fb",
  ["#1f2430"] = "#eef1f6",
}

local function themed(color)
  if color == "" then return nil end
  return light[color] and { light = light[color], dark = color } or color
end

local function style(foreground, background, reverse)
  local key = foreground .. "|" .. background .. "|" .. tostring(reverse)
  if not styles[key] then
    styles[key] = rex.tui.style({ fg = themed(foreground), bg = themed(background), reverse = reverse or nil })
  end
  return styles[key]
end

local function receive(line)
  local message = rex.json.decode(line)
  local block = blocks[message.block]
  if not block then return end
  if message.height then block.cache.rows = {} end
  for y, runs in pairs(message.rows or {}) do
    local spans = {}
    for i, run in ipairs(runs) do spans[i] = style(run[2], run[3], run[4])(run[1]) end
    block.cache.rows[tonumber(y)] = spans
  end
  if message.status then
    block.cache.status = message.status
    if block.state.path ~= message.status.path then block.state.path = message.status.path end
    if block.cache.title ~= message.status.title then
      block.cache.title = message.status.title
      block:set_title(message.status.title)
    end
  end
  if message.rows or message.height then block:redraw() end
end

local function fail(text)
  for _, block in pairs(blocks) do
    block.cache.error = text
    block:redraw()
  end
end

-- ! Rex kills a process when the callback that started it returns, and block
-- ! callbacks run one at a time, so one plugin-level callback waits on it.
local function run()
  local process, problem = rex.exec.start({ binary, "serve" }, {
    stdin = true,
    timeout = 10 * 365 * 24 * 3600, -- ! the default stops the tracker after 30 s
    env = { PATH = rex.exec.login_path() },
    stdout = function(chunk)
      partial = partial .. chunk
      while true do
        local stop = partial:find("\n", 1, true)
        if not stop then break end
        local line = partial:sub(1, stop - 1)
        partial = partial:sub(stop + 1)
        local ok, err = pcall(receive, line)
        if not ok then rex.log("warn", "tracker: " .. tostring(err)) end
      end
    end,
  })
  starting = false
  if not process then
    fail("Could not start " .. binary .. ": " .. tostring(problem))
    return
  end
  helper, partial = process, ""
  for _, line in ipairs(waiting) do process:write(line) end
  waiting = {}
  local result = process:wait()
  helper = nil
  fail("The tracker stopped (" .. tostring(result and result.code) .. "). Press any key to restart it.")
end

local function send(block, message)
  message.block = block.id
  local line = rex.json.encode(message) .. "\n"
  if helper and helper:write(line) then return end
  waiting[#waiting + 1] = line
  if not starting then
    starting = true
    rex.after(0.01, run)
  end
end

local function start(block)
  send(block, { view = block.cache.view, path = block.state.path or block.options.path or "" })
end

local function revive()
  for _, block in pairs(blocks) do
    if block.cache.error then
      block.cache.error = nil
      start(block)
      if block.cache.width then send(block, { size = { block.cache.width, block.cache.height } }) end
    end
  end
end

local function draw(self, frame)
  if frame.width ~= self.cache.width or frame.height ~= self.cache.height then
    self.cache.width, self.cache.height = frame.width, frame.height
    send(self, { size = { frame.width, frame.height } })
  end
  if self.cache.error then
    frame:print(1, 1, self.cache.error)
    return
  end
  for y = 1, frame.height do
    local spans = self.cache.rows[y]
    if spans then frame:print(1, y, table.unpack(spans)) end
  end
end

local function close(self)
  if blocks[self.id] then
    blocks[self.id] = nil
    send(self, { close = true })
  end
end

local function press(self, key)
  revive()
  send(self, { key = key })
end

local function mouse(self, event)
  local kind = event.kind
  if kind == "wheel" then
    if (event.dy or 0) == 0 then return end
    kind = event.dy < 0 and "wheelup" or "wheeldown"
  elseif kind == "press" and event.button ~= "left" then
    return
  end
  if kind == "move" then return end
  send(self, { mouse = kind, x = event.x - 1, y = event.y - 1 })
end

local named = {
  "left", "right", "up", "down", "home", "end", "pageup", "pagedown",
  "enter", "tab", "escape", "backspace", "delete", "space",
  "shift+left", "shift+right", "shift+up", "shift+down", "shift+tab", "shift+enter", "shift+backspace",
}
local controls = { "s", "z", "y", "n", "d", "x", "c", "v" }

local function tracker(view, title, description)
  local kind = rex.block_type({
    name = "noah.tracker." .. view,
    title = title,
    description = description,
    options = { path = "string?" },
    repeats = { "up", "down", "left", "right", "pageup", "pagedown", "backspace", "shift+left", "shift+right" },
    create = function(self)
      blocks[self.id] = self
      self.cache.rows, self.cache.view = {}, view
      start(self)
    end,
    draw = draw,
    close = close,
  })
  kind.on.mouse = mouse

  local function bind(key)
    kind.keys[key] = function(self) press(self, key) end
  end
  for _, key in ipairs(named) do bind(key) end
  for _, key in ipairs(controls) do bind("ctrl+" .. key) end
  -- ! Lua blocks have no catch-all key handler, so each character is bound.
  for key in ("abcdefghijklmnopqrstuvwxyz0123456789[]\\-=,./'&()!#_~+"):gmatch(".") do bind(key) end
  for key in ("abcdefghijklmnopqrstuvwxyz"):gmatch(".") do bind("shift+" .. key) end

  kind.methods.open = {
    description = "Opens a .mod file in this block. A path with no file starts a new song.",
    args = { path = "string" },
    run = function(self, args)
      revive()
      send(self, { view = view, path = args.path })
      return {}
    end,
  }
  kind.methods.play = {
    description = "Plays the song from the start.",
    run = function(self)
      revive()
      send(self, { play = true })
      return {}
    end,
  }
  kind.methods.stop = {
    description = "Stops playback.",
    run = function(self)
      send(self, { play = false })
      return {}
    end,
  }
  kind.methods.key = {
    description = "Presses a key in this block, such as space, ctrl+s or z.",
    args = { key = "string" },
    run = function(self, args)
      press(self, args.key)
      return {}
    end,
  }
  kind.methods.status = {
    description = "Returns the file, the position and whether the song is playing or has unsaved changes.",
    run = function(self) return self.cache.status or {} end,
  }
  return kind
end

tracker("pattern", "Tracker Pattern", "Edits and plays the patterns of a .mod song.")
tracker("scopes", "Tracker Scopes", "Shows each channel of a .mod song as it plays, and mutes them.")
tracker("samples", "Tracker Samples", "Lists and edits the samples of a .mod song.").methods.load = {
  description = "Loads an audio file into a sample slot, 1 to 31. Without a slot, it replaces the selected sample.",
  args = { path = "string", slot = "number?" },
  run = function(self, args)
    revive()
    send(self, { load = args.path, slot = args.slot })
    return {}
  end,
}

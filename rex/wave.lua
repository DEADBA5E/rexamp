-- ! ~/.config/rex/wave.lua is a link to this file, and the binary is built one folder above it.
local binary = rex.fs.realpath(rex.fs.script_dir() .. "/wave.lua"):match("^(.*)/rex/[^/]*$") .. "/wave"
local blocks, waiting, styles = {}, {}, {}
local helper, starting, partial = nil, false, ""

-- ! The helper draws for a dark theme. These are the same colours for a light one.
local light = {
  ["#f0f0f0"] = "#1c1c1c",
  ["#8a8a8a"] = "#666666",
  ["#4a4a4a"] = "#8c8c8c",
  ["#34d058"] = "#14762f",
  ["#7fb2ff"] = "#0a55c4",
  ["#2c3e5c"] = "#cfe0fb",
}

local function themed(color)
  if color == "" then return nil end
  return light[color] and { light = light[color], dark = color } or color
end

local function style(foreground, background, reverse)
  local key = foreground .. "|" .. background .. "|" .. tostring(reverse)
  if not styles[key] then
    styles[key] = rex.tui.style({
      fg = themed(foreground),
      bg = themed(background),
      reverse = reverse or nil,
    })
  end
  return styles[key]
end

local function receive(line)
  local message = rex.json.decode(line)
  local block = blocks[message.block]
  if not block then return end
  if message.closed then
    blocks[message.block] = nil
    block:close()
    return
  end
  if message.height then block.cache.rows = {} end
  for y, runs in pairs(message.rows or {}) do
    local spans = {}
    for i, run in ipairs(runs) do spans[i] = style(run[2], run[3], run[4])(run[1]) end
    block.cache.rows[tonumber(y)] = spans
  end
  local status = message.status
  if status then
    if status.path ~= "" then
      if block.cache.library then
        block.state.library = status.path
      else
        block.state.path, block.state.position, block.state.playing = status.path, status.position, status.playing
      end
    end
    block.state.title = status.title
    block:set_title(status.title)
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
    timeout = 10 * 365 * 24 * 3600, -- ! the default stops the player after 30 s
    env = { PATH = rex.exec.login_path() },
    stdout = function(chunk)
      partial = partial .. chunk
      while true do
        local stop = partial:find("\n", 1, true)
        if not stop then break end
        local line = partial:sub(1, stop - 1)
        partial = partial:sub(stop + 1)
        local ok, err = pcall(receive, line)
        if not ok then rex.log("warn", "wave: " .. tostring(err)) end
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
  fail("The player stopped (" .. tostring(result and result.code) .. "). Press any key to restart it.")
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

local function revive()
  for _, block in pairs(blocks) do
    if block.cache.error then
      block.cache.error = nil
      send(block, { library = block.cache.library and (block.state.library or "") or nil })
      if block.cache.width then send(block, { size = { block.cache.width, block.cache.height } }) end
      if block.state.path then
        send(block, { open = block.state.path, at = block.state.position or 0, paused = not block.state.playing })
      end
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

local player = rex.block_type({
  name = "noah.wave.player",
  title = "Audio Player",
  description = "Plays an audio file and shows its waveform.",
  options = { path = "string?" },
  create = function(self)
    blocks[self.id] = self
    self.cache.rows = {}
    if self.state.path then
      send(self, { open = self.state.path, at = self.state.position or 0, paused = true })
    elseif self.options.path then
      send(self, { open = self.options.path })
    else
      send(self, {})
    end
  end,
  draw = draw,
  close = close,
})

local function bind(kind, name, message)
  kind.keys[name] = function(self)
    revive()
    send(self, message)
  end
end

for _, key in ipairs({ "left", "right" }) do
  bind(player, key, { key = key })
  bind(player, "shift+" .. key, { key = key, shift = true })
end
for _, key in ipairs({ "up", "down", "0", "1", "2", "3", "4", "5", "6", "7", "8", "9", "+", "=", "-", "[", "]", "n", "p", "q" }) do bind(player, key, { key = key }) end
bind(player, "space", { key = " " })

local function mouse(self, event)
  local kind = event.kind
  if kind == "wheel" then
    if (event.dy or 0) == 0 then return end
    kind = event.dy < 0 and "wheelup" or "wheeldown"
  elseif kind == "press" and event.button ~= "left" then
    return
  end
  send(self, { mouse = kind, x = event.x - 1, y = event.y - 1 })
end

player.on.mouse = mouse

player.methods.open = {
  description = "Plays an audio file in this block.",
  args = { path = "string", paused = "boolean?" },
  run = function(self, args)
    revive()
    send(self, { open = args.path, paused = args.paused })
    return {}
  end,
}
player.methods.seek = {
  description = "Moves to a time, in seconds.",
  args = { seconds = "number" },
  run = function(self, args)
    send(self, { seek = args.seconds })
    return {}
  end,
}
player.methods.toggle = {
  description = "Plays or pauses.",
  run = function(self)
    send(self, { toggle = true })
    return {}
  end,
}
player.methods.status = {
  description = "Returns the file, position and whether it is playing.",
  run = function(self)
    return {
      path = self.state.path or "",
      title = self.state.title or "",
      position = self.state.position or 0,
      playing = self.state.playing or false,
    }
  end,
}

local library = rex.block_type({
  name = "noah.wave.library",
  title = "Music Library",
  description = "Lists a .cdb music library by BPM, key and more, and plays tracks in the audio player.",
  options = { path = "string?" },
  repeats = { "up", "down" },
  create = function(self)
    blocks[self.id] = self
    self.cache.rows, self.cache.library = {}, true
    send(self, { library = self.state.library or self.options.path or "" })
  end,
  draw = draw,
  close = close,
})
library.on.mouse = mouse

for _, key in ipairs({ "left", "right", "up", "down" }) do bind(library, key, { key = key }) end
for name, key in pairs({ enter = "\r", tab = "\t", backspace = "\127", escape = "\27", space = " " }) do
  bind(library, name, { key = key })
end
-- ! Lua blocks have no catch-all key handler, so searching binds each character.
for key in ("abcdefghijklmnopqrstuvwxyz0123456789/.-&'(),!?#"):gmatch(".") do bind(library, key, { key = key }) end
for key in ("abcdefghijklmnopqrstuvwxyz"):gmatch(".") do bind(library, "shift+" .. key, { key = key:upper() }) end

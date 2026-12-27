-- ! ~/.config/rex/acidrack.lua is a link to this file, and the binary is built one folder above it.
local binary = rex.fs.realpath(rex.fs.script_dir() .. "/acidrack.lua"):match("^(.*)/rex/[^/]*$") .. "/acidrack"
local blocks, waiting, styles = {}, {}, {}
local helper, starting, partial = nil, false, ""

local function style(foreground, background)
  local key = foreground .. background
  if not styles[key] then
    styles[key] = rex.tui.style({ fg = foreground, bg = background })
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
    for i, run in ipairs(runs) do spans[i] = style(run[2], run[3])(run[1]) end
    block.cache.rows[tonumber(y)] = spans
  end
  if message.status then
    block.cache.status = message.status
    if block.state.path ~= message.status.path then block.state.path = message.status.path end
    local title = block.cache.view == "transport" and message.status.title or block.cache.name
    if block.cache.title ~= title then
      block.cache.title = title
      block:set_title(title)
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
    timeout = 10 * 365 * 24 * 3600, -- ! the default stops the rack after 30 s
    env = { PATH = rex.exec.login_path() },
    stdout = function(chunk)
      partial = partial .. chunk
      while true do
        local stop = partial:find("\n", 1, true)
        if not stop then break end
        local line = partial:sub(1, stop - 1)
        partial = partial:sub(stop + 1)
        local ok, err = pcall(receive, line)
        if not ok then rex.log("warn", "acidrack: " .. tostring(err)) end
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
  fail("The rack stopped (" .. tostring(result and result.code) .. "). Press any key to restart it.")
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
  send(self, { mouse = kind, x = event.x - 1, y = event.y - 1 })
end

local named = {
  "left", "right", "up", "down", "enter", "tab", "escape", "backspace", "delete", "space", "shift+up", "shift+down",
}

local function acidrack(view, title, description)
  local kind = rex.block_type({
    name = "noah.acidrack." .. view,
    title = title,
    description = description,
    options = { path = "string?" },
    repeats = { "up", "down", "left", "right", "shift+up", "shift+down", "[", "]" },
    create = function(self)
      blocks[self.id] = self
      self.cache.rows, self.cache.view, self.cache.name = {}, view, title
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
  for _, key in ipairs({ "s", "y", "z" }) do bind("ctrl+" .. key) end
  -- ! Lua blocks have no catch-all key handler, so each character is bound.
  for key in ("abcdefghijklmnopqrstuvwxyz0123456789[]-="):gmatch(".") do bind(key) end

  local function method(name, about, args, message)
    kind.methods[name] = {
      description = about,
      args = args,
      run = function(self, given)
        revive()
        send(self, message(given or {}))
        return {}
      end,
    }
  end
  method("open", "Opens a song in this block. A .json path with no file starts a new song.", { path = "string" },
    function(a) return { view = view, path = a.path } end)
  method("play", "Plays the song from the start.", nil, function() return { play = true } end)
  method("stop", "Stops playback.", nil, function() return { play = false } end)
  method("key", "Presses a key in this block, such as space, ctrl+s or a.", { key = "string" },
    function(a) return { key = a.key } end)
  method("turn", "Turns a knob, such as bass1.cutoff or master, to a value from 0 to 127.", { knob = "string", value = "number" },
    function(a) return { knob = a.knob, value = math.floor(math.min(math.max(a.value, 0), 127)) } end)
  kind.methods.status = {
    description = "Returns the file, the tempo, the bar and whether the song is playing or has unsaved changes.",
    run = function(self) return self.cache.status or {} end,
  }
end

acidrack("transport", "Acidrack", "Plays and stops the rack, with its tempo, delay, drive and compressor.")
acidrack("bass1", "Acidrack Bass 1", "The rack's first bass synth and its patterns.")
acidrack("bass2", "Acidrack Bass 2", "The rack's second bass synth and its patterns.")
acidrack("drums", "Acidrack Drums", "The rack's drum machine and its patterns.")

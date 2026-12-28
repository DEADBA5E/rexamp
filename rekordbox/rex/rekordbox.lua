-- ! ~/.config/rex/rekordbox.lua is a link to this file, and the binary is built one folder above it.
local binary = rex.fs.realpath(rex.fs.script_dir() .. "/rekordbox.lua"):match("^(.*)/rex/[^/]*$") .. "/rekordbox"
local blocks, waiting, styles = {}, {}, {}
local helper, starting, partial = nil, false, ""
-- ! restarts counts the helper's exits within a few seconds of starting, so one that keeps failing waits for a key,
-- ! while one that ran a while and was stopped, as for a rebuild, always comes back.
local restarts = 0
local revive
local watcher, watch

-- ! The helper draws for a dark theme, and sends the wave's colors for both as "#dark|#light". These are the
-- ! light theme's versions of the other colors it sends.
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
  local dark, on_light = color:match("^(#%x+)|(#%x+)$")
  if dark then return { light = on_light, dark = dark } end
  return light[color] and { light = light[color], dark = color } or color
end

-- ! kept counts the entries of styles. A playing wave sends new shades all the time, so styles starts over once it
-- ! holds a few thousand rather than grow for as long as Rex runs.
local kept = 0

local function style(foreground, background, reverse)
  local key = foreground .. "|" .. background .. "|" .. tostring(reverse)
  if not styles[key] then
    if kept >= 4096 then styles, kept = {}, 0 end
    kept = kept + 1
    styles[key] = rex.tui.style({
      fg = themed(foreground),
      bg = themed(background),
      reverse = reverse or nil,
    })
  end
  return styles[key]
end

local function session_of(block)
  if block.cache.session then return block.cache.session end
  for _, session in ipairs((rex.call("session.list", {}) or {}).sessions or {}) do
    for _, other in ipairs((rex.call("session.list_blocks", { session_id = session.session_id }) or {}).blocks or {}) do
      if other.block_id == block.id then
        block.cache.session = session.session_id
        return session.session_id
      end
    end
  end
end

local function open_beside(block, playlist)
  local wide = (block.cache.width or 0) >= 130
  local _, problem = rex.call("session.new_split", {
    session_id = session_of(block),
    anchor_id = block.id,
    direction = wide and "horizontal" or "vertical",
    side = "after",
    focus = true,
    layout = { block = { flavor = "noah.rekordbox.library", options = { path = block.state.library, playlist = playlist } } },
  })
  if problem then rex.log("warn", "rekordbox: opening a playlist: " .. tostring(problem)) end
end

local function open_player(block, path)
  local wide = (block.cache.width or 0) >= 130
  local _, problem = rex.call("session.new_split", {
    session_id = session_of(block),
    anchor_id = block.id,
    direction = wide and "horizontal" or "vertical",
    side = "before",
    focus = false,
    layout = { block = { flavor = "noah.rekordbox.player", options = { path = path } } },
  })
  if problem then rex.log("warn", "rekordbox: opening a player: " .. tostring(problem)) end
end

-- ! toggle_cover closes the cover pane this player opened, if it is still open, or else opens one on the
-- ! player's right: a terminal running rekordbox cover for this player, a third of the width, without
-- ! taking focus. The pane's ID lives in the block's state, so a reload still finds it. When the list of
-- ! blocks can't be read, it does nothing rather than open a second pane.
local function toggle_cover(block)
  local session = session_of(block)
  local open = block.state.cover
  if open then
    local list, problem = rex.call("session.list_blocks", { session_id = session })
    if problem or not list then
      rex.log("warn", "rekordbox: finding the cover: " .. tostring(problem))
      return
    end
    for _, other in ipairs(list.blocks or {}) do
      if other.block_id == open then
        local _, closing = rex.call("block.close", { session_id = session, block_id = open })
        if closing then
          rex.log("warn", "rekordbox: closing the cover: " .. tostring(closing))
        else
          block.state.cover = nil
        end
        return
      end
    end
    block.state.cover = nil
  end
  local reply, problem = rex.call("session.new_split", {
    session_id = session,
    anchor_id = block.id,
    direction = "horizontal",
    side = "after",
    ratio = 0.67,
    focus = false,
    layout = { block = { flavor = "com.superlogical.terminal.shell", label = "cover", options = { shell = "none", command = { binary, "cover", block.id } } } },
  })
  if problem then
    rex.log("warn", "rekordbox: opening the cover: " .. tostring(problem))
    return
  end
  block.state.cover = ((reply or {}).block_ids or {})[1]
end

local function receive(line)
  local message = rex.json.decode(line)
  local block = blocks[message.block]
  if not block then return end
  if message.closed then
    blocks[message.block] = nil
    block:close()
    watch()
    return
  end
  -- ! Rex refuses API calls while it reads a process, so this waits for a callback of the block.
  if message.split then block:after(0.01, function() open_beside(block, message.split) end) end
  if message.player then block:after(0.01, function() open_player(block, message.player) end) end
  if message.cover then block:after(0.01, function() toggle_cover(block) end) end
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
        block.state.library, block.state.playlist, block.state.folded = status.path, status.playlist, status.folded
      else
        block.state.path, block.state.position, block.state.playing = status.path, status.position, status.playing
        block.state.queue, block.state.shuffle = status.queue, status.shuffle
      end
      block.state.view = status.view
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
        if not ok then rex.log("warn", "rekordbox: " .. tostring(err)) end
      end
    end,
  })
  starting = false
  if not process then
    fail("Could not start " .. binary .. ": " .. tostring(problem))
    return
  end
  helper, partial = process, ""
  local started = os.time()
  for _, line in ipairs(waiting) do process:write(line) end
  waiting = {}
  local result = process:wait()
  helper = nil
  if os.time() - started >= 5 then restarts = 0 end
  -- ! The audio plays on in `rekordbox audio` for a few seconds, for the next helper to take over.
  if restarts < 3 then
    restarts = restarts + 1
    fail("Restarting the player...")
    rex.after(0.5, revive)
    return
  end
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

-- ! Closing a tab keeps its blocks running, in no window, for as long as the close can be undone.
-- ! The helper hears which blocks are in no window, so that it pauses them and plays elsewhere.
-- ! revive leaves out hidden blocks, so one that shows again with an error is revived then.
-- ! Rex refuses API calls while it reads a process, so this runs only in callbacks of a block.
local function reconcile()
  local ids = {}
  for id in pairs(blocks) do ids[#ids + 1] = id end
  if #ids == 0 then return end
  local found = rex.call("target.resolve", { kinds = { "block" }, queries = ids })
  local shown
  for _, result in ipairs(found and found.results or {}) do
    local block = blocks[result.query]
    local hidden = not (result.status == "resolved" and result.target.window_id)
    if block and hidden ~= (block.cache.hidden or false) then
      block.cache.hidden = hidden
      if not block.cache.error then
        send(block, { hidden = hidden })
      elseif not hidden then
        shown = true
      end
    end
  end
  if shown then revive() end
end

-- ! One block at a time carries the timer that calls reconcile.
watch = function()
  if watcher and blocks[watcher.id] == watcher then return end
  local _, block = next(blocks)
  watcher = block
  if not block then return end
  block:after(2, function()
    if watcher ~= block then return end
    watcher = nil
    reconcile()
    watch()
  end)
end

revive = function()
  for _, block in pairs(blocks) do
    if block.cache.error and not block.cache.hidden then
      block.cache.error = nil
      send(block, block.cache.library and { start = true, library = block.state.library or "", playlist = block.state.playlist, tree = block.cache.tree, folded = block.state.folded, view = block.state.view } or { start = true })
      if block.cache.width then send(block, { size = { block.cache.width, block.cache.height } }) end
      if block.state.path then
        send(block, { open = block.state.path, queue = block.state.queue, at = block.state.position or 0, paused = not block.state.playing, view = block.state.view, shuffle = block.state.shuffle })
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

-- ! Rex also closes every block when it stops the plugin, to reload it or to stop itself, and by then
-- ! the plugin's server connection is gone. Those blocks come back, so their audio plays on in
-- ! `rekordbox audio` for the next helper to take over, and stops a few seconds later if none does.
local function close(self)
  if not blocks[self.id] then return end
  blocks[self.id] = nil
  local _, problem = rex.call("session.list", {})
  if problem then return end
  watch()
  send(self, { close = true })
end

local player = rex.block_type({
  name = "noah.rekordbox.player",
  title = "Audio Player",
  description = "Plays an audio file and shows its waveform.",
  options = { path = "string?" },
  create = function(self)
    blocks[self.id] = self
    watch()
    self.cache.rows = {}
    if self.state.path then
      send(self, { start = true, open = self.state.path, queue = self.state.queue, at = self.state.position or 0, paused = true, view = self.state.view, shuffle = self.state.shuffle })
    elseif self.options.path then
      send(self, { start = true, open = self.options.path })
    else
      send(self, { start = true })
    end
  end,
  draw = draw,
  close = close,
})

-- ! fresh is for keys that can play, which need the hidden players first.
local function bind(kind, name, message, fresh)
  kind.keys[name] = function(self)
    restarts = 0
    revive()
    if fresh then reconcile() end
    send(self, message)
  end
end

for _, key in ipairs({ "left", "right" }) do
  bind(player, key, { key = key })
  bind(player, "shift+" .. key, { key = key, shift = true })
end
for _, key in ipairs({ "up", "down", "0", "1", "2", "3", "4", "5", "6", "7", "8", "9", "+", "=", "-", "[", "]", "b", "c", "n", "p", "r", "s", "e", "q" }) do bind(player, key, { key = key }) end
bind(player, "space", { key = " " })
bind(player, "shift+s", { key = "S" })
bind(player, "ctrl+z", { key = "\26" })
bind(player, "escape", { key = "\27" })

local function mouse(self, event)
  local kind = event.kind
  if kind == "wheel" then
    if (event.dy or 0) == 0 then return end
    kind = event.dy < 0 and "wheelup" or "wheeldown"
  elseif kind == "press" and event.button ~= "left" then
    return
  end
  local shift = tostring(event.mods or ""):find("shift", 1, true) ~= nil
  send(self, { mouse = kind, x = event.x - 1, y = event.y - 1, shift = shift })
end

local function rects(node, found)
  if node.block_id then found[node.block_id] = node.rect end
  if node.split then
    rects(node.split.before, found)
    rects(node.split.after, found)
  end
  return found
end

local function layout_around(self)
  local view = rex.call("session.view", { session_id = session_of(self) }) or {}
  for _, window in ipairs(view.windows or {}) do
    for _, layer in ipairs(window.layers or {}) do
      local found = layer.layout and rects(layer.layout, {}) or {}
      if found[self.id] then return found end
    end
  end
  return {}
end

-- ! Rex keeps a drag's position inside the block where it began, so a drag that left is one on the edge.
-- ! This finds the library block touching that edge, and the row beside the pointer if they are side by side.
local function neighbour(self, event)
  local dx = event.x <= 1 and -1 or event.x >= (self.cache.width or 0) and 1 or 0
  local dy = event.y <= 1 and -1 or event.y >= (self.cache.height or 0) and 1 or 0
  if dx == 0 and dy == 0 then return end
  self.cache.around = self.cache.around or layout_around(self)
  local mine = self.cache.around[self.id]
  if not mine then return end
  local near = 0.01
  local down = (self.cache.height + 4) / mine[4]
  local x = dx < 0 and mine[1] - near or dx > 0 and mine[1] + mine[3] + near or mine[1] + mine[3] * event.x / self.cache.width
  local y = mine[2] + event.y / down
  if dx == 0 then y = dy < 0 and mine[2] - near or mine[2] + mine[4] + near end
  for id, rect in pairs(self.cache.around) do
    local other = blocks[id]
    if other and other ~= self and other.cache.library and not other.cache.tree
      and x >= rect[1] and x < rect[1] + rect[3] and y >= rect[2] and y < rect[2] + rect[4] then
      return other, dx == 0 and 100000 or math.floor((y - rect[2]) * down + 0.5) - 1
    end
  end
end

local function library_mouse(self, event)
  if event.kind == "press" then
    self.cache.around = nil
    reconcile()
  end
  mouse(self, event)
  if event.kind ~= "move" and event.kind ~= "release" then return end
  local target, y = neighbour(self, event)
  if self.cache.hovered and self.cache.hovered ~= target then send(self.cache.hovered, { mouse = "hover", y = -1 }) end
  self.cache.hovered = target
  if not target then return end
  send(target, { mouse = "hover", x = 1, y = y })
  if event.kind == "release" then
    self.cache.hovered = nil
    -- ! The block under the pointer knows the exact row, so it gets a moment to take the tracks first.
    self:after(0.2, function() send(target, { mouse = "drop", x = 1, y = y }) end)
  end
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
player.methods.cover = {
  description = "Opens the cover art pane beside the player, or closes it, as the c key does.",
  run = function(self)
    self:after(0.01, function() toggle_cover(self) end)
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
player.methods.play = {
  description = "Plays, and does nothing if it is already playing.",
  run = function(self)
    send(self, { playing = true })
    return {}
  end,
}
player.methods.pause = {
  description = "Pauses, and does nothing if it is already paused.",
  run = function(self)
    send(self, { playing = false })
    return {}
  end,
}
player.methods.status = {
  description = "Returns the file, position, and whether it is playing and shuffling.",
  run = function(self)
    return {
      path = self.state.path or "",
      title = self.state.title or "",
      position = self.state.position or 0,
      playing = self.state.playing or false,
      playlist = self.state.queue and self.state.queue.name or "",
      shuffle = self.state.shuffle or false,
    }
  end,
}

local library = rex.block_type({
  name = "noah.rekordbox.library",
  title = "Music Library",
  description = "Lists a .cdb music library by BPM, key and more, and plays tracks in the audio player.",
  options = { path = "string?", playlist = "string?" },
  repeats = { "up", "down", "shift+up", "shift+down" },
  create = function(self)
    blocks[self.id] = self
    watch()
    self.cache.rows, self.cache.library = {}, true
    send(self, {
      start = true,
      library = self.state.library or self.options.path or "",
      playlist = self.state.playlist or self.options.playlist,
      view = self.state.view,
    })
  end,
  draw = draw,
  close = close,
})
library.on.mouse = library_mouse

local tree = rex.block_type({
  name = "noah.rekordbox.tree",
  title = "Music Sets",
  description = "Lists the folders and playlists of a .cdb library, with the tracks left to star or archive in each.",
  options = { path = "string?" },
  repeats = { "up", "down" },
  create = function(self)
    blocks[self.id] = self
    watch()
    self.cache.rows, self.cache.library, self.cache.tree = {}, true, true
    send(self, { start = true, library = self.state.library or self.options.path or "", tree = true, folded = self.state.folded, view = self.state.view })
  end,
  draw = draw,
  close = close,
})
tree.on.mouse = mouse
for _, key in ipairs({ "left", "right", "up", "down" }) do bind(tree, key, { key = key }) end
for name, key in pairs({ enter = "\r", space = " " }) do bind(tree, name, { key = key }, true) end
for _, key in ipairs({ "s", "e", "n", "p", ".", "q" }) do bind(tree, key, { key = key }) end
bind(tree, "shift+s", { key = "S" })
bind(tree, "ctrl+z", { key = "\26" })
bind(tree, "escape", { key = "\27" })

for _, key in ipairs({ "left", "right", "up", "down" }) do bind(library, key, { key = key }) end
for _, key in ipairs({ "up", "down" }) do bind(library, "shift+" .. key, { key = key, shift = true }) end
for name, key in pairs({ enter = "\r", tab = "\t", backspace = "\127", escape = "\27", space = " " }) do
  bind(library, name, { key = key }, name == "enter" or name == "space")
end
bind(library, "ctrl+z", { key = "\26" })
-- ! Lua blocks have no catch-all key handler, so searching binds each character.
for key in ("abcdefghijklmnopqrstuvwxyz0123456789/.-&'(),!?#"):gmatch(".") do bind(library, key, { key = key }) end
for key in ("abcdefghijklmnopqrstuvwxyz"):gmatch(".") do bind(library, "shift+" .. key, { key = key:upper() }) end

-- ! ? opens a block's full help. Rex wants the character itself: it ignores shift+/ because what shift types
-- ! depends on the keyboard layout. The library binds ? with its search characters, where it also types in a search.
for _, kind in ipairs({ player, tree }) do bind(kind, "?", { key = "?" }) end

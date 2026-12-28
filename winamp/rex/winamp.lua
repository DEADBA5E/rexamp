-- ! ~/.config/rex/winamp.lua is a link to this file, and the binary is built one folder above it.
local binary = rex.fs.realpath(rex.fs.script_dir() .. "/winamp.lua"):match("^(.*)/rex/[^/]*$") .. "/winamp"
local blocks, waiting, styles, kept = {}, {}, {}, 0
local helper, starting, partial = nil, false, ""
-- ! send is defined below, beside the helper it starts, and used above it.
local send

local function style(foreground, background)
  local key = foreground .. background
  if not styles[key] then
    -- ! The spectrum mixes many shades, so the cache starts over before it grows large.
    if kept >= 4096 then styles, kept = {}, 0 end
    styles[key], kept = rex.tui.style({ fg = foreground, bg = background }), kept + 1
  end
  return styles[key]
end

-- session_blocks is the session of a block and every block in it, detached ones too.
local function session_blocks(block)
  for _, session in ipairs((rex.call("session.list", {}) or {}).sessions or {}) do
    local listed = (rex.call("session.list_blocks", { session_id = session.session_id }) or {}).blocks or {}
    for _, other in ipairs(listed) do
      if other.block_id == block.id then return session.session_id, listed end
    end
  end
end

local function session_of(block) return (session_blocks(block)) end

-- ! Rex can't size a window, so the torn-off one is shaped through macOS, as JavaScript for
-- ! Automation. The window is found by its title, which starts with the tab's label, once it appears.
-- ! "read" returns its frame; "shape" gives it a size and, if known, a place, never taller than the
-- ! screen. It needs Accessibility access for Rex Server; without it this does nothing.
local frame_script = [[
function run(argv) {
  ObjC.import("AppKit")
  const prefix = argv[0] + " - "
  const rex = Application("System Events").processes.byName("Rex")
  for (let i = 0; i < 30; i++) {
    const found = rex.windows().filter((w) => w.name().startsWith(prefix))
    if (found.length > 0) {
      const w = found[0]
      if (argv[1] === "read") return JSON.stringify(w.size().concat(w.position()))
      const screen = $.NSScreen.mainScreen.visibleFrame.size.height
      const size = [Number(argv[2]), Math.min(Number(argv[3]), screen)]
      const place = argv.length > 5 ? [Number(argv[4]), Math.max(0, Number(argv[5]))] : null
      // ! Rex lays out a new window after it appears, so the frame is set until it holds twice in a row.
      let held = 0
      for (let j = 0; j < 30 && held < 2; j++) {
        const now = w.size()
        if (Math.abs(now[0] - size[0]) < 2 && Math.abs(now[1] - size[1]) < 2) {
          held++
        } else {
          held = 0
          w.size = size
          if (place) w.position = place
        }
        delay(0.2)
      }
      return held >= 2 ? "shaped " + size : "did not hold " + w.size()
    }
    delay(0.1)
  }
  return "no window " + prefix
}
]]

-- label is the label of the block's tab, which titles the window it is torn into.
local function label(block)
  local view = rex.call("session.view", { session_id = session_of(block) }) or {}
  for _, window in ipairs(view.windows or {}) do
    for _, layer in ipairs(window.layers or {}) do
      for _, other in ipairs(layer.blocks or {}) do
        if other.block_id == block.id then return window.label end
      end
    end
  end
end

local function trace(text) rex.log("warn", "winamp: window: " .. text) end

local function osa(args)
  local argv = { "osascript", "-l", "JavaScript", "-e", frame_script }
  for _, a in ipairs(args) do argv[#argv + 1] = tostring(a) end
  trace("shaping with " .. table.concat(args, " ", 2))
  local result, problem = rex.exec(argv)
  trace("shaping: " .. tostring(result and result.stdout) .. tostring(result and result.stderr) .. tostring(problem or ""))
end

-- ! Moving a tab to a new window is an action of the Rex app, which the server asks it to do.
local function detach(block)
  local apps = {}
  for _, client in ipairs((rex.call("client.list", {}) or {}).clients or {}) do
    if client.info and client.info.kind == "app" then apps[#apps + 1] = client.client_id end
  end
  -- ! A click does not say which app it came from, and moving a tab in the wrong one would be worse than nothing.
  if #apps ~= 1 then
    rex.log("warn", "winamp: moving the tab needs exactly one Rex app, found " .. #apps)
    return
  end
  -- ! Both actions work on the focused tab and window, which the click on A has just focused. Rex refuses
  -- ! to tear off a tab that is already alone in its window; closing that window sends the tab back home.
  local function perform(action)
    local _, problem = rex.call("client.perform", {
      client_id = apps[1],
      action = action,
      session_id = session_of(block),
      block_id = block.id,
    })
    return problem
  end
  local name = label(block)
  trace("A on tab " .. tostring(name))
  local problem = perform("client.tab.move_to_new_window")
  trace("tear off: " .. (problem and tostring(problem) or "ok"))
  if problem and tostring(problem):find("not_supported", 1, true) then
    -- ! The torn-off window's frame is kept before it closes, so the next one comes back the same.
    local result = rex.exec({ "osascript", "-l", "JavaScript", "-e", frame_script, tostring(name), "read" })
    trace("read: " .. tostring(result and result.stdout) .. tostring(result and result.stderr))
    local ok, frame = pcall(rex.json.decode, result and result.stdout or "")
    if ok and type(frame) == "table" and #frame == 4 then block.state.torn_frame = frame end
    problem = perform("client.window.close")
    trace("close: " .. (problem and tostring(problem) or "ok"))
  elseif not problem and name then
    local f = block.state.torn_frame or { 720, 1215 }
    local args = { name, "shape", f[1], f[2] }
    if f[3] and f[4] then args[5], args[6] = f[3], f[4] end
    -- ! Shaping waits for the window and holds the frame for a moment, so it runs after this call returns.
    block:after(0.3, function() osa(args) end)
  end
  if problem then rex.log("warn", "winamp: moving the tab: " .. tostring(problem)) end
end

-- ! Winamp's column as the window command lays it out: main and equalizer the same height, the playlist
-- ! nearly twice that. A move splits the anchor's space, and a resize sets the border of the split that
-- ! holds both blocks, so these shares give the ratios.
local share = { main = 0.26, equalizer = 0.27, playlist = 0.47 }

-- panes finds the equalizer and playlist blocks in the session of a main block. Each is the block, and
-- whether it is placed in a window: Rex detaches a hidden one, which keeps running out of the layout. A
-- block in the main block's window comes before a detached one, and that before one in another window.
local function panes(main)
  local session, listed = session_blocks(main)
  local window
  for _, other in ipairs(listed or {}) do
    if other.block_id == main.id then window = other.window_id end
  end
  local found, rank = {}, {}
  for _, other in ipairs(listed or {}) do
    local block = blocks[other.block_id]
    local view = block and block.cache.view
    if view == "equalizer" or view == "playlist" then
      local shown = other.placement == "placed"
      local r = (shown and other.window_id == window) and 3 or (not shown and 2) or 1
      if r > (rank[view] or 0) then
        found[view], rank[view] = { block = block, shown = shown }, r
      end
    end
  end
  return session, found
end

-- report tells a main block which panes show, to light its EQ and PL buttons.
local function report(main, found)
  if not found then found = select(2, panes(main)) end
  local function shown(view) return found[view] ~= nil and found[view].shown end
  send(main, { panes = { equalizer = shown("equalizer"), playlist = shown("playlist") } })
end

local function report_all()
  for _, block in pairs(blocks) do
    if block.cache.view == "main" then report(block) end
  end
end

-- toggle shows or hides the equalizer or playlist pane of a main block's tab, as Winamp's EQ and PL
-- buttons show and hide its windows. It never makes or closes a block: without one there is nothing to do.
local function toggle(main, view)
  local session, found = panes(main)
  local pane = found[view]
  if not session or not pane then
    report(main, found)
    return
  end
  local function call(method, args)
    args.session_id = session
    local _, problem = rex.call(method, args)
    if problem then rex.log("warn", "winamp: " .. view .. ": " .. method .. ": " .. tostring(problem)) end
    return problem
  end
  local function move(anchor, ratio)
    return call("session.move_block", {
      block_id = pane.block.id, anchor_block_id = anchor, direction = "vertical", side = "after", ratio = ratio,
    })
  end
  local function resize(before, after, ratio)
    call("session.resize_pane", { before_block_id = before, after_block_id = after, direction = "vertical", ratio = ratio })
  end
  local equalizer, playlist = found.equalizer, found.playlist
  if pane.shown then
    call("session.detach_block", { block_id = pane.block.id })
  elseif view == "equalizer" then
    if not move(main.id, share.main / (share.main + share.equalizer)) and playlist and playlist.shown then
      resize(pane.block.id, playlist.block.id, share.main + share.equalizer)
    end
  elseif equalizer and equalizer.shown then
    if not move(equalizer.block.id, share.equalizer / (share.equalizer + share.playlist)) then
      resize(main.id, pane.block.id, share.main)
    end
  else
    move(main.id, share.main / (share.main + share.playlist))
  end
  report(main)
end

local function receive(line)
  local message = rex.json.decode(line)
  local block = blocks[message.block]
  if not block then return end
  -- ! Rex refuses API calls while it reads a process, so this waits for a callback of the block.
  if message.detach then block:after(0.01, function() detach(block) end) end
  if message.pane then block:after(0.01, function() toggle(block, message.pane) end) end
  if message.height then block.cache.rows = {} end
  for y, runs in pairs(message.rows or {}) do
    local spans = {}
    for i, run in ipairs(runs) do spans[i] = style(run[2], run[3])(run[1]) end
    block.cache.rows[tonumber(y)] = spans
  end
  if message.status then
    block.cache.status = message.status
    local title = block.cache.view == "main" and message.status.title or block.cache.name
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
        if not ok then rex.log("warn", "winamp: " .. tostring(err)) end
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
  fail("Winamp stopped (" .. tostring(result and result.code) .. "). Press any key to restart it.")
end

function send(block, message)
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
      send(block, { view = block.cache.view })
      if block.cache.width then send(block, { size = { block.cache.width, block.cache.height } }) end
      if block.cache.view == "main" then block:after(0.01, function() report(block) end) end
    end
  end
end

-- ! A method returns its result at once, which the helper can't give, so another run of the binary does.
local function ask(method, given)
  local result, problem = rex.exec({ binary, "ask", method, rex.json.encode(given) })
  if not result then error(problem, 0) end
  if not result.ok then error((result.stderr:gsub("%s+$", "")), 0) end
  return rex.json.decode(result.stdout)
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
    -- ! A closed pane's button goes dark. A closing block runs no more callbacks, so a main block's do it.
    if self.cache.view ~= "main" then
      for _, block in pairs(blocks) do
        if block.cache.view == "main" then block:after(0.3, function() report(block) end) end
      end
    end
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
  "left", "right", "up", "down", "home", "end", "pageup", "pagedown",
  "enter", "tab", "escape", "backspace", "delete", "space", "shift+up", "shift+down",
}

local function winamp(view, title, description)
  local kind = rex.block_type({
    name = "noah.winamp." .. view,
    title = title,
    description = description,
    options = { path = "string?" },
    repeats = { "up", "down", "left", "right", "pageup", "pagedown", "backspace", "shift+up", "shift+down", "[", "]" },
    create = function(self)
      blocks[self.id] = self
      self.cache.rows, self.cache.view, self.cache.name = {}, view, title
      send(self, { view = view })
      -- ! The window command makes the three blocks one after another, so the panes are looked at once all are there.
      self:after(0.5, report_all)
      -- ! Rex creates the block again after a restart, which must not replace the playlist or make noise.
      if self.options.path and not self.state.opened then
        self.state.opened = true
        send(self, { open = self.options.path })
      end
    end,
    draw = draw,
    close = close,
  })
  kind.on.mouse = mouse

  local function bind(key)
    kind.keys[key] = function(self) press(self, key) end
  end
  for _, key in ipairs(named) do bind(key) end
  for _, key in ipairs({ "a", "s", "u" }) do bind("ctrl+" .. key) end
  -- ! Lua blocks have no catch-all key handler, so each character is bound.
  for key in ("abcdefghijklmnopqrstuvwxyz0123456789[]\\-=,./'&()!#_~+"):gmatch(".") do bind(key) end
  for key in ("abcdefghijklmnopqrstuvwxyz"):gmatch(".") do bind("shift+" .. key) end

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
  method("open", "Replaces the playlist with a file, folder or .m3u playlist, and plays it.",
    { path = "string", paused = "boolean?" }, function(a) return { open = a.path, paused = a.paused } end)
  method("add", "Adds a file, folder or .m3u playlist to the end of the playlist.",
    { path = "string" }, function(a) return { add = a.path } end)
  method("seek", "Moves to a time, in seconds.", { seconds = "number" }, function(a) return { seek = a.seconds } end)
  method("volume", "Sets the volume, from 0 to 100.", { percent = "number" },
    function(a) return { volume = math.floor(a.percent) } end)
  method("key", "Presses a key in this block, such as x, space or ctrl+s.", { key = "string" },
    function(a) return { key = a.key } end)
  kind.methods.skins = {
    description = "Lists the installed skins by the names that skin takes, and marks the active one.",
    run = function() return ask("skins", {}) end,
  }
  kind.methods.skin = {
    description = "Shows a Winamp 2 skin by its name in the skins folder or its path, or no skin for an empty name. "
      .. "pixels draws the skin's own pixels. Choosing a skin drops any theme. Returns what is active.",
    args = { name = "string?", pixels = "boolean?" },
    run = function(self, given)
      local active = ask("skin", given or {})
      revive()
      -- ! The file found is sent, so both processes mean the same skin.
      send(self, { skin = given and given.name and active.file, pixels = given and given.pixels })
      return active
    end,
  }
  kind.methods.theme = {
    description = "Sets the colors of every Winamp block, over a skin's colors, and saves them. "
      .. "accent is a #rrggbb color to derive the whole theme from. palette sets colors by name: "
      .. "background, panel, screen, selection, text, dim, accent, highlight; the others are derived. "
      .. "points is 1, 2 or 3 hues: 1 (the default) derives every color from accent's hue, 2 gives accent "
      .. "and highlight the opposite hue, 3 gives accent a second hue and highlight and selection a third. "
      .. "No arguments goes back to the skin's colors, or the default ones. Returns the colors shown.",
    args = { accent = "string?", palette = "object?", points = "number?" },
    run = function(self, given)
      local answer = ask("theme", given or {})
      revive()
      send(self, { theme = answer.save })
      answer.save = nil
      return answer
    end,
  }
  for name, about in pairs({
    play = "Plays, and does nothing if it is already playing.",
    pause = "Pauses, and does nothing if it is not playing.",
    stop = "Stops playback.",
    next = "Goes to the next track.",
    previous = "Goes to the previous track.",
  }) do
    method(name, about, nil, function() return { ["do"] = name } end)
  end
  kind.methods.status = {
    description = "Returns the track, the position and whether it is playing.",
    run = function(self) return self.cache.status or {} end,
  }
end

winamp("main", "Winamp", "Winamp's main window: the clock, spectrum, volume and playback buttons.")
winamp("equalizer", "Winamp Equalizer", "Winamp's ten-band equalizer, with presets.")
winamp("playlist", "Winamp Playlist", "Winamp's playlist: loads files, folders and .m3u playlists.")

// The poster stays visible if WebGL or any of the scene assets are unavailable.
async function createEarth(host) {
  const globe = document.createElement('canvas')
  const sky = document.createElement('canvas')
  sky.id = 'stars'
  const gl = globe.getContext('webgl', {
    antialias: false, alpha: false, depth: false, preserveDrawingBuffer: true
  })
  if (!gl) throw new Error('WebGL unavailable')

  async function load(url) {
    const response = await fetch(url)
    if (!response.ok) throw new Error(url)
    return response
  }
  async function image(url) {
    const img = new Image()
    img.src = url
    await img.decode()
    return img
  }
  const {shader, catalog, day, night, clouds, switches} = host.dataset
  const [source, buffer, ...maps] = await Promise.all([
    load(shader).then(r => r.text()), load(catalog).then(r => r.arrayBuffer()),
    image(day), image(night), image(clouds), image(switches)
  ])
  const program = gl.createProgram()
  function compile(type, code) {
    const part = gl.createShader(type)
    gl.shaderSource(part, code)
    gl.compileShader(part)
    if (!gl.getShaderParameter(part, gl.COMPILE_STATUS)) throw new Error(gl.getShaderInfoLog(part))
    gl.attachShader(program, part)
    gl.deleteShader(part)
  }
  compile(gl.VERTEX_SHADER, 'attribute vec2 p;void main(){gl_Position=vec4(p,0.,1.);}')
  compile(gl.FRAGMENT_SHADER, source)
  gl.linkProgram(program)
  if (!gl.getProgramParameter(program, gl.LINK_STATUS)) throw new Error(gl.getProgramInfoLog(program))
  gl.useProgram(program)

  // A single triangle covers the viewport.
  const position = gl.getAttribLocation(program, 'p')
  gl.bindBuffer(gl.ARRAY_BUFFER, gl.createBuffer())
  gl.bufferData(gl.ARRAY_BUFFER, new Float32Array([-1,-1, 3,-1, -1,3]), gl.STATIC_DRAW)
  gl.enableVertexAttribArray(position)
  gl.vertexAttribPointer(position, 2, gl.FLOAT, false, 0, 0)

  const locationOf = name => gl.getUniformLocation(program, name)
  const samplers = ['land', 'lights', 'weather', 'switches']
  maps.forEach((img, i) => {
    gl.activeTexture(gl.TEXTURE0 + i)
    gl.bindTexture(gl.TEXTURE_2D, gl.createTexture())
    // The timing table holds packed minutes, so never color correct or interpolate it.
    const timing = samplers[i] === 'switches'
    if (timing) gl.pixelStorei(gl.UNPACK_COLORSPACE_CONVERSION_WEBGL, gl.NONE)
    gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA, gl.RGBA, gl.UNSIGNED_BYTE, img)
    // Mirroring keeps both the cloud detail and its shadows continuous at tile edges.
    const weather = samplers[i] === 'weather'
    for (const axis of [gl.TEXTURE_WRAP_S, gl.TEXTURE_WRAP_T]) {
      gl.texParameteri(gl.TEXTURE_2D, axis, weather ? gl.MIRRORED_REPEAT : gl.CLAMP_TO_EDGE)
    }
    const filter = timing ? gl.NEAREST : gl.LINEAR
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, filter)
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, weather ? gl.LINEAR_MIPMAP_LINEAR : filter)
    if (weather) gl.generateMipmap(gl.TEXTURE_2D)
    gl.uniform1i(locationOf(samplers[i]), i)
  })

  // Early November, with day length at 44 degrees north.
  const rad = Math.PI / 180
  const decl = -16.34 * rad
  const duration = 24 / Math.PI * Math.acos(-Math.tan(44 * rad) * Math.tan(decl))
  const rise = 12 - duration / 2
  gl.uniform1f(locationOf('decl'), decl)
  gl.uniform1f(locationOf('rise'), rise)
  gl.uniform1f(locationOf('duration'), duration)
  const size = locationOf('size')
  const hour = locationOf('hour')
  const wind = locationOf('wind')
  const phase = locationOf('weatherPhase')
  const drawStars = projectStars(sky, new Float32Array(buffer))
  host.append(globe, sky)
  globe.addEventListener('webglcontextlost', () => {
    host.classList.remove('active')
    host.style.removeProperty('background-image')
  })
  saveFrameOnReload(host, globe, sky)

  return function draw(start, end, reduced) {
    if (gl.isContextLost()) return
    const scale = Math.min(devicePixelRatio, 2100 / innerWidth, 1500 / innerHeight)
    const w = Math.round(innerWidth * scale)
    const h = Math.round(innerHeight * scale)
    if (globe.width !== w || globe.height !== h || !host.classList.contains('active')) {
      globe.width = sky.width = w
      globe.height = sky.height = h
      gl.viewport(0, 0, w, h)
      gl.uniform2f(size, w, h)
    }

    // Compress the night into 75 minutes before dawn and 25 minutes per screen after dusk.
    const y = Math.max(0, scrollY)
    let time
    if (y < start) time = rise - 1.25 * (1 - y / start)
    else if (y < end) time = rise + duration * (y - start) / (end - start)
    else time = 24 - rise + Math.min(rise - 1, (y - end) / innerHeight * 25 / 60)
    const screens = reduced ? 0 : y / innerHeight
    gl.uniform1f(hour, time)
    gl.uniform1f(wind, .12 * screens)
    gl.uniform1f(phase, .85 * screens)
    gl.drawArrays(gl.TRIANGLES, 0, 3)

    // Slow the sky to one fifth speed, switching anchors while stars are invisible.
    const anchor = time < 12 ? rise : 24 - rise
    const daylight = Math.sin(Math.max(-.5, Math.min(1.5, (time - rise) / duration)) * Math.PI)
    drawStars(anchor + (time - anchor) * .2, Math.min(1, Math.max(0, .42 - daylight * 3.1)))
    if (!host.classList.contains('active')) {
      host.classList.add('active')
      setTimeout(() => {
        host.style.removeProperty('background-image')
        host.classList.remove('restoring')
      }, 350)
    }
  }
}

function projectStars(canvas, stars) {
  const ctx = canvas.getContext('2d')
  const rad = Math.PI / 180
  const {sin, cos} = Math
  // Convert right ascension and declination to unit vectors once. Keep magnitude in slot 2.
  for (let i = 0; i < stars.length; i += 4) {
    const ra = stars[i] * rad
    const dec = stars[i + 1] * rad
    stars[i] = cos(ra) * cos(dec)
    stars[i + 1] = sin(ra) * cos(dec)
    stars[i + 3] = sin(dec)
  }
  return function drawStars(time, alpha) {
    const {width: w, height: h} = canvas
    ctx.clearRect(0, 0, w, h)
    if (alpha < .005) return
    const rotation = ((time - 12) * 15.04107 + 222.54) * rad
    const c = cos(rotation), s = sin(rotation)
    const u = sin(10 * rad), v = cos(10 * rad)
    // Match the camera tilt, aspect adjustment and horizon in earth.frag.
    const scale = Math.max(h, w / 1.6)
    const z = Math.min(1, Math.max(0, (w / h - .48) / 1.1))
    const center = w * (.56 + .175 * z * z * (3 - 2 * z))
    ctx.fillStyle = '#d2e3ff'
    for (let i = 0; i < stars.length; i += 4) {
      const front = c * stars[i] + s * stars[i + 1]
      const depth = -(v * front + u * stars[i + 3])
      if (depth < .25) continue
      const x = 3.25 * (-s * stars[i] + c * stars[i + 1]) / depth
      const y = 3.25 * (v * stars[i + 3] - u * front) / depth
      const left = center + x * scale
      const top = h * .407 + (2.85 - y) * scale
      if (left < 0 || left > w || top < 0 || top > h || x*x + y*y < 8.15 || y < 0) continue
      const power = Math.min(1, Math.pow(1.72, 3.8 - stars[i + 2]))
      const radius = (.77 + power * 1.32) * Math.max(1, w / 1550)
      ctx.globalAlpha = alpha * (.34 + .66 * power)
      ctx.beginPath()
      ctx.arc(left, top, radius, 0, 2 * Math.PI)
      ctx.fill()
      if (power > .3) {
        ctx.globalAlpha *= .09
        ctx.beginPath()
        ctx.arc(left, top, radius * 2.8, 0, 2 * Math.PI)
        ctx.fill()
      }
    }
  }
}

function saveFrameOnReload(host, globe, sky) {
  addEventListener('pagehide', () => {
    if (!host.classList.contains('active')) return
    try {
      const frame = document.createElement('canvas')
      frame.width = globe.width
      frame.height = globe.height
      const ctx = frame.getContext('2d')
      ctx.drawImage(globe, 0, 0)
      ctx.globalCompositeOperation = 'screen'
      ctx.drawImage(sky, 0, 0)
      sessionStorage.setItem('earth-frame', JSON.stringify({
        url: location.href, width: innerWidth, height: innerHeight,
        image: frame.toDataURL('image/webp', .94),
        theme: document.body.style.getPropertyValue('--morning'),
        light: host.style.getPropertyValue('--first-light'),
        progress: document.documentElement.style.getPropertyValue('--progress')
      }))
    } catch { /* Storage may be disabled or full. */ }
  })
}

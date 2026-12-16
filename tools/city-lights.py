"""Generate the GPU timing table from Natural Earth's 10m populated places (simple).

Run with Python, NumPy and Pillow. The input is ne_10m_populated_places_simple.geojson
from https://github.com/nvkelso/natural-earth-vector/tree/master/geojson
Only the table is needed by the site.
"""
import json
import math
import sys
from pathlib import Path

import numpy as np
from PIL import Image

# Match the 100 by 50 degree crop of the NASA lights texture.
width, height = 2048, 1024
lon = np.linspace(-50, 50, width, endpoint=False) + 50 / width
lat = np.linspace(70, 20, height, endpoint=False) - 25 / height
best = np.full((height, width), np.inf)
table = np.zeros((height, width, 3), dtype=np.uint8)

# Encode dawn and dusk to the nearest minute in two 12 bit integers.
def times(x, y, population):
    phi, decl = map(math.radians, (y, -16.34))
    # A model of dusk switches. Large cities start slightly earlier.
    size = min(1, max(0, (math.log10(max(1, population)) - 4) / 3))
    threshold = math.radians(-3.5 + 2.5 * size)
    cosine = (math.sin(threshold) - math.sin(phi) * math.sin(decl)) / (math.cos(phi) * math.cos(decl))
    half_day = 4 * math.degrees(math.acos(max(-1, min(1, cosine))))
    noon = 720 - 4 * (x - 3)
    dawn, dusk = round(noon - half_day), round(noon + half_day)
    return dawn >> 4, (dawn % 16) * 16 + (dusk >> 8), dusk % 256


places = json.loads(Path(sys.argv[1]).read_text())['features']
for feature in places:
    x, y = feature['geometry']['coordinates']
    if not (-50 <= x <= 50 and 20 <= y <= 70):
        continue
    population = feature['properties']['pop_max']
    # Give large metro areas a wider catchment without swallowing nearby towns.
    radius = min(.35, math.sqrt(max(0, population)) / 8000)
    cols = slice(*np.searchsorted(lon, [x - 6, x + 6]))
    rows = slice(*np.searchsorted(-lat, [-y - 3, -y + 3]))
    dx = (lon[cols] - x) * math.cos(math.radians(y))
    distance = dx**2 + (lat[rows, None] - y)**2 - radius**2
    region = best[rows, cols]
    closer = distance < region
    region[closer] = distance[closer]
    table[rows, cols][closer] = times(x, y, population)

# Empty areas use the local solar angle in the shader.
output = Path(__file__).resolve().parents[1] / 'docs/earth/switches.png'
Image.fromarray(table).save(output, optimize=True)

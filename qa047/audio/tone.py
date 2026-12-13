import math, struct, sys
frame = struct.pack("<2400h", *(int(4096 * math.sin(2*math.pi*660*i/48000)) for i in range(2400)))
while True:
    sys.stdout.buffer.write(frame)

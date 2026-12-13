import asyncio
import math
import struct
from cryptography.hazmat.primitives.ciphers.aead import AESGCM
from websockets.exceptions import ConnectionClosed
from websockets.asyncio.server import serve

AAD = b"yechat-audio-key-v1\naudio-smoke"
SEND = AESGCM(b"\x22" * 32)
RECEIVE = AESGCM(b"\x11" * 32)
asked = sent = received = 0
dropped_at = None

async def peer(socket):
    global asked, dropped_at
    assert socket.request.path == '/voice'
    assert socket.request.headers['Authorization'] == 'Bearer test'
    attempt = int(socket.request.headers["X-YeChat-Audio-Attempt"])
    if attempt <= asked:
        print("NONCE_REPLAY invalid attempt", flush=True)
        await socket.close(code=1008)
        return
    asked = attempt
    if dropped_at is not None and asyncio.get_running_loop().time() < dropped_at + 5:
        await socket.close(code=1013)
        return
    is_resumed = dropped_at is not None
    print(f"ATTACHED resumed={is_resumed} attempt={attempt}", flush=True)

    async def output():
        global sent, dropped_at
        try:
            while True:
                sent += 1
                i = sent
                header = struct.pack(">Q", i)
                tone = struct.pack("<320h", *(int(8192 * math.sin(2 * math.pi * 440 * (i*320+j)/16000)) for j in range(320)))
                await socket.send(header + SEND.encrypt(b"\0"*4 + header, tone, AAD))
                if dropped_at is None and i >= 105:
                    dropped_at = asyncio.get_running_loop().time()
                    print("TEST_LINK_DROPPED", flush=True)
                    socket.transport.abort()
                    return
                await asyncio.sleep(0.02)
        except ConnectionClosed:
            return

    async def receive():
        global received
        frames = 0
        try:
            async for packet in socket:
                assert len(packet) == 664
                head = packet[:8]
                sequence = struct.unpack(">Q", head)[0]
                if sequence <= received:
                    print("NONCE_REPLAY client audio counter did not increase", flush=True)
                    await socket.close(code=1008)
                    return
                samples = RECEIVE.decrypt(b"\0"*4 + head, packet[8:], AAD)
                assert len(samples) == 640
                received = sequence
                frames += 1
                if frames == 25 and is_resumed:
                    print("CAPTURE_RESUME_VALID", flush=True)
        except ConnectionClosed:
            return

    async with asyncio.TaskGroup() as group:
        group.create_task(output())
        group.create_task(receive())

async def main():
    async with serve(peer, "127.0.0.1", 18891, compression=None):
        print("LISTENING", flush=True)
        await asyncio.Future()

asyncio.run(main())

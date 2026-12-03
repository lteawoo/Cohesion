# Video playback

Open a video in the file explorer to play it. Use **Playback settings → Quality** to change resolution while watching. The player keeps the current position when you switch. The number in the menu measures the shorter edge, so 720p applies to landscape and portrait video.

| Playback mode | When Cohesion uses it | What the server sends |
| --- | --- | --- |
| Original | The browser accepts the original media, such as an H.264 MP4 or VP8 WebM | The original file with HTTP range requests |
| Source resolution | An H.264 8-bit 4:2:0 video has no frame reordering and has suitable keyframes for independent segments | HLS with the original video stream. Mono or stereo AAC-LC is copied. Other audio is encoded to stereo AAC. Silent videos stay silent. |
| Compatible resolution | The source requires video conversion, the browser rejects source playback, or you choose a smaller size | HLS segments with H.264 video and AAC audio, generated as requested |

Cohesion offers compatible sizes up to the shorter edge of the source, capped at 2160p. Lower choices include 1080p, 720p and 480p when available. Automatic conversion prefers a size up to 1080p. File size alone does not determine whether a video opens.

### Format coverage

Cohesion recognizes MP4, MOV, M4V, MKV, WebM, AVI, MTS, M2TS, MPG, MPEG, VOB, WMV, ASF, FLV, F4V, OGV, 3GP, 3G2, M2V and MXF. A binary MPEG transport stream can also open with the `.ts` extension. TypeScript text with the same extension opens in the code viewer. Playback depends on the tracks inside the container and the decoders installed on the server.

### Verified playback

The following 16-second samples were opened through the file explorer in desktop Chrome on macOS. Verification included rendering video, decoding an audio tone and seeking to nine seconds.

| Container | Video and audio | Playback path |
| --- | --- | --- |
| MP4, MOV, 3GP | H.264 + AAC | Original |
| WebM | VP8 + Opus | Original |
| MKV, FLV, TS, M2TS | H.264 + AAC-LC | Source resolution, both tracks copied |
| MKV | H.264 + AC-3 or DTS | Source resolution, audio converted to AAC |
| MKV | HEVC + AAC | Compatible resolution |
| AVI | MPEG-4 Part 2 + MP3 | Compatible resolution |
| MPEG program stream, VOB | MPEG-2 + MP2 | Compatible resolution |
| MXF | MPEG-2 + PCM | Compatible resolution |
| OGV | VP8 + Opus | Compatible resolution |
| WMV | WMV2 + WMAV1 | Compatible resolution |

The H.264/AAC MKV also switched from 540p to 480p and back to source resolution during playback. Mobile devices, Safari, Firefox and other track combinations have separate decoder behavior and were outside this playback check.

### Server requirements

The media probe uses `ffprobe`. Source-resolution HLS requires `ffmpeg` with the input demuxer and MPEG-TS output. Audio conversion uses the AAC encoder. Compatible video conversion requires an H.264 encoder (`libx264` or `libopenh264`) and a decoder for the input. On Windows the server checks the active configuration directory’s `media-tools` folder first. Both tools can also be installed on the server process’s PATH. The basic MP4 player can still open supported MP4 files without either tool.

The server reads the file through its authorized descriptor. It selects the first video stream excluding cover art and the first audio stream. It checks keyframe timestamps before offering source-resolution HLS. Reordered H.264 frames, long keyframe gaps or a probe that exceeds its time or output budget lead to compatible video conversion. Corrupt, encrypted or undecodable media can still fail to open.

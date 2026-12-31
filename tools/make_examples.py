"""Write the made-up exports: python tools/make_examples.py (needs Pillow, for the pictures)

Nobody wrote these chats, and nobody is in them. They follow the layout of real
exports as far as that is known, and hold the cases that need care: repeated
exports, edited messages, Vietnamese titles, short chats, a password, text that
could act on a vault, parts of a kind the program does not know, a Facebook
export in two ZIPs, encrypted chats, a message request, and photos with and
without a date.
"""
import datetime, io, json, pathlib, random, shutil, uuid, zipfile
from PIL import Image, ImageDraw

out = pathlib.Path(__file__).resolve().parent.parent / "samples"
shutil.rmtree(out, ignore_errors=True)
out.mkdir()
space = uuid.UUID(int=7)


def when(day, minute=0):
    return datetime.datetime.fromisoformat(day + "+07:00") + datetime.timedelta(minutes=minute)


def write_zip(name, files):
    with zipfile.ZipFile(out / name, "w", zipfile.ZIP_DEFLATED) as z:
        for path, data in files.items():
            info = zipfile.ZipInfo(path, (2026, 12, 30, 12, 0, 0))
            info.compress_type = zipfile.ZIP_DEFLATED
            z.writestr(info, data if isinstance(data, (bytes, str)) else json.dumps(data, ensure_ascii=False))


# Claude ----------------------------------------------------------------

def claude(name, day, *said, project=None):
    chat = str(uuid.uuid5(space, "claude" + name + day))
    messages, parent = [], "00000000-0000-4000-8000-000000000000"
    for i, part in enumerate(said):
        blocks = part if isinstance(part, list) else [{"type": "text", "text": part}]
        files = [b for b in blocks if b.get("file_name")]
        blocks = [b for b in blocks if not b.get("file_name")]
        at = when(day, 2 * i).astimezone(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%S.000000Z")
        me = str(uuid.uuid5(space, chat + str(i)))
        messages.append({"uuid": me, "text": "\n".join(b.get("text", "") for b in blocks), "content": blocks,
                         "sender": "assistant" if i % 2 else "human", "created_at": at, "updated_at": at,
                         "attachments": [f for f in files if "extracted_content" in f],
                         "files": [{"file_name": f["file_name"]} for f in files], "parent_message_uuid": parent})
        parent = me
    return {"uuid": chat, "name": name, "summary": "", "created_at": messages[0]["created_at"] if messages else when(day).isoformat(),
            "updated_at": messages[-1]["created_at"] if messages else when(day).isoformat(),
            "account": {"uuid": str(uuid.uuid5(space, "me"))}, "project_uuid": project, "chat_messages": messages}


arm = str(uuid.uuid5(space, "arm"))
pid = claude("Tuning the PID loop of a line follower", "2026-09-14 20:10",
             "My line-following robot swings from side to side on straight parts. I use a **PID** loop at 100 Hz. Where do I start?",
             "Start with P only.\n\n1. Set I and D to zero.\n2. Raise P until the robot just begins to swing.\n3. Take about 60% of that value.\n4. Add D until the swing dies out quickly.\n\n"
             "| Term | Too low | Too high |\n|---|---|---|\n| P | slow in curves | swings |\n| D | swing stays | shakes from noise |\n\n"
             "The loop itself is short:\n\n```python\nerror = target - position\nintegral += error * dt\nturn = kp * error + ki * integral + kd * (error - last) / dt\nlast = error\n```\n\n"
             "In formula form: $u = K_p e + K_i \\int e\\,dt + K_d \\frac{de}{dt}$.",
             "P = 0.8 swings, so I use 0.5. What about the sensor noise?",
             "Filter the position before the D term. A running mean of three readings is enough at 100 Hz.", project=arm)
pid_later = json.loads(json.dumps(pid))
extra = claude("x", "2026-10-02 19:00", "It works now with P 0.5 and D 0.04. Thank you!",
               "Good. Write both values in your lab notes together with the battery voltage, because a full battery makes the same P stronger.")
for m, parent in zip(extra["chat_messages"], (pid["chat_messages"][-1]["uuid"], None)):
    m["parent_message_uuid"] = parent or extra["chat_messages"][0]["uuid"]
pid_later["chat_messages"] += extra["chat_messages"]
pid_later["updated_at"] = extra["updated_at"]

circuit = claude("Mạch cầu ba pha và điện trở phanh", "2026-10-21 21:30",
                 "Giải thích giúp mình vì sao cần điện trở phanh khi động cơ giảm tốc?",
                 "Khi giảm tốc, động cơ chạy như máy phát và trả năng lượng về tụ một chiều. Điện áp trên tụ tăng lên.\n\n"
                 "- **Không có điện trở phanh:** biến tần báo lỗi quá áp.\n- **Có điện trở phanh:** năng lượng biến thành nhiệt trên điện trở.\n\n"
                 "Công suất cần chọn theo số lần phanh trong một phút, không chỉ theo công suất động cơ.",
                 "Vậy mình đo điện áp ở đâu cho an toàn?",
                 "Đo ở hai cực DC+ và DC-, sau khi đã ngắt nguồn và chờ tụ xả hết. Thời gian chờ thường ghi trên vỏ biến tần.")
plan = claude("Study plan for the machine elements exam", "2026-11-03 08:15",
              [{"type": "text", "text": "Make me a two week study plan for machine elements. Here are the chapters."},
               {"file_name": "chapters.txt", "file_type": "txt", "extracted_content": "1 Bolts\n2 Gears\n3 Shafts\n4 Bearings"},
               {"file_name": "timetable.png"}],
              [{"type": "thinking", "thinking": "The exam is in two weeks."},
               {"type": "text", "text": "Here is a plan with one chapter every three days and two days for old exams."},
               {"type": "tool_use", "name": "artifacts", "input": {
                   "id": "plan", "command": "create", "title": "Two week plan", "type": "text/markdown",
                   "content": "# Two week plan\n\n- Day 1 to 3: bolts\n- Day 4 to 6: gears\n- Day 7 to 9: shafts\n- Day 10 to 12: bearings\n- Day 13 and 14: old exams"}},
               {"type": "tool_result", "content": []}],
              "Swap gears and shafts please.",
              [{"type": "tool_use", "name": "artifacts", "input": {
                  "id": "plan", "command": "update", "old_str": "- Day 4 to 6: gears\n- Day 7 to 9: shafts", "new_str": "- Day 4 to 6: shafts\n- Day 7 to 9: gears"}},
               {"type": "text", "text": "Done. Shafts now come first."}])
wifi = claude("Router settings", "2026-11-20 22:05",
              "The router asks for a login. password: Tr4ng-An!2026 does not work. Is the format wrong?",
              "The format looks fine. Reset the router with the small button on the back for ten seconds, then use the login printed under it. "
              "Change that login right after, and never paste the new one into a chat.",
              "It works. " + "Next I want separate Wi-Fi names for guests and for the ESP32 boards, because the boards only know 2.4 GHz. " * 8,
              "Make a guest network with its own name, limited to 2.4 GHz, and leave the main name on both bands. " * 6)
vault = claude("How do links, tags and tasks work in Obsidian?", "2026-12-05 10:00",
               "Show me the syntax for links, tags and tasks in Obsidian.",
               "Link to a note with [[Home]] and show other words with [[Home|start page]]. A tag is #project/robot. A task looks like this:\n\n- [ ] solder the board\n\n"
               "A comment between %% two percent signs %% is hidden, and ![[picture.png]] shows a picture.\n\n```dataview\nLIST FROM #project\n```\n\n"
               "None of these should come alive in the archive note. They are shown as they were written. " * 1 + "Try them in a note of your own. " * 25)
new_part = claude("Song ideas for the guitar", "2026-12-12 18:40",
                  "Give me a chord row in E minor for a slow guitar song.",
                  [{"type": "text", "text": "Try Em, C, G, D with one bar each, then Am, Em, B7, Em for the bridge. " + "Let the low E ring through the change to C. " * 30},
                   {"type": "chord_sheet", "chords": ["Em", "C", "G", "D"], "bars": 4}])
old = [pid, circuit]
new = [pid_later, circuit, plan, wifi, vault, new_part,
       claude("", "2026-12-20 09:00", "What is the boiling point of water at 3,000 m?", "About 90 °C."),
       claude("Unit check", "2026-12-20 15:30", "Is 1 bar the same as 100 kPa?", "Yes, exactly 100 kPa."),
       claude("Empty one", "2026-12-21 09:00")]
projects = [{"uuid": arm, "name": "Line-following robot", "description": "", "docs": []}]
users = [{"uuid": str(uuid.uuid5(space, "me")), "full_name": "Example Person", "email_address": "person@example.com"}]
write_zip("claude export October.zip", {"conversations.json": old, "projects.json": projects, "users.json": users})
write_zip("claude export December.zip", {"conversations.json": new, "projects.json": projects, "users.json": users})


# ChatGPT ---------------------------------------------------------------

def chatgpt(title, day, *said, other=None):
    ident = str(uuid.uuid5(space, "gpt" + title + day))
    root = "client-created-root"
    nodes, parent = {root: {"id": root, "message": None, "parent": None, "children": []}}, root
    for i, part in enumerate(said):
        me = str(uuid.uuid5(space, ident + str(i)))
        content = part if isinstance(part, dict) else {"content_type": "text", "parts": [part]}
        nodes[me] = {"id": me, "parent": parent, "children": [], "message": {
            "id": me, "author": {"role": "assistant" if i % 2 else "user", "metadata": {}}, "create_time": when(day, 3 * i).timestamp(),
            "content": content, "status": "finished_successfully", "weight": 1.0, "metadata": {}, "recipient": "all"}}
        nodes[parent]["children"].append(me)
        parent = me
    if other:  # a first try that was edited away
        me = str(uuid.uuid5(space, ident + "other"))
        nodes[me] = {"id": me, "parent": root, "children": [], "message": {
            "id": me, "author": {"role": "user", "metadata": {}}, "create_time": when(day, -1).timestamp(),
            "content": {"content_type": "text", "parts": [other]}, "weight": 1.0, "metadata": {}, "recipient": "all"}}
        nodes[root]["children"].insert(0, me)
    return {"title": title, "create_time": when(day).timestamp(), "update_time": when(day, 3 * len(said)).timestamp(), "mapping": nodes,
            "moderation_results": [], "current_node": parent, "conversation_id": ident, "id": ident, "is_archived": False}


gpt = [
    chatgpt("IELTS writing task 2 structure", "2026-08-30 16:20",
            "How should I build an IELTS writing task 2 essay about public transport?",
            "Use four paragraphs.\n\n1. **Introduction:** say the question in your own words and give your view.\n2. **First reason:** one idea, one example.\n3. **Second reason:** the same again.\n4. **Conclusion:** your view in one sentence.\n\n" + "Keep every paragraph on one idea, and use the vocabulary you are sure of. " * 18,
            "Is 'moreover' too formal?", "It is fine once in an essay. Twice already looks like a habit.", other="IELTS essay help"),
    chatgpt("Quà sinh nhật cho mẹ", "2026-09-28 12:00",
            "Gợi ý quà sinh nhật cho mẹ, khoảng 500 nghìn, mẹ thích trồng cây.",
            "Một chậu lan hồ điệp nhỏ, hoặc bộ dụng cụ làm vườn có túi đựng. Nếu mẹ có ban công, một chậu tự tưới sẽ dùng được lâu hơn."),
    chatgpt("ESP32 reads the wheel sensor twice", "2026-11-09 23:10",
            "My ESP32 counts every edge of the wheel sensor twice. The interrupt is on CHANGE.",
            "CHANGE fires on the rising and on the falling edge, so each slot counts twice. Use RISING, and ignore edges that come within 200 µs:\n\n"
            "```cpp\nvoid IRAM_ATTR tick() {\n  uint32_t now = micros();\n  if (now - last > 200) { count++; last = now; }\n}\n```\n\n" + "Check the signal with a scope if the count still jumps, because a weak pull-up resistor gives slow edges. " * 10,
            "Fixed. RISING and 200 µs did it.", "Good. Note the resistor value too, in case you change the sensor."),
]
copy = json.loads(json.dumps(gpt[2]))  # the same chat, saved again under another id
copy.update(title="ESP32 wheel sensor (copy)", conversation_id=str(uuid.uuid5(space, "copy")), id=str(uuid.uuid5(space, "copy")))
copy["create_time"] += 86400
gpt.append(copy)
write_zip("chatgpt export.zip", {"conversations.json": gpt, "user.json": {"id": "user-example", "email": "person@example.com"},
                                "chat.html": "<html><body>made-up</body></html>", "message_feedback.json": []})


# Pictures ----------------------------------------------------------------

def scene(seed, taken=None, zone=None, size=(640, 420)):
    """Hills under a sky, a different one for each seed."""
    r = random.Random(seed)
    w, h = size
    im = Image.new("RGB", size)
    d = ImageDraw.Draw(im)
    top, low = r.choice([((40, 70, 140), (250, 190, 140)), ((90, 160, 230), (225, 240, 250)), ((25, 25, 60), (140, 90, 130))])
    for y in range(h):
        d.line([(0, y), (w, y)], tuple(a + (b - a) * y // h for a, b in zip(top, low)))
    x, y = r.randrange(80, w - 80), r.randrange(50, h // 2)
    d.ellipse([x - 32, y - 32, x + 32, y + 32], (255, 236, 170))
    for n in range(3):
        base, points = h * (5 + n) // 8, [(0, h)]
        for k in range(9):
            points.append((w * k // 8, base - r.randrange(10, 80)))
        d.polygon(points + [(w, h)], (30 + 25 * n, 90 - 18 * n, 70 - 15 * n))
    exif = Image.Exif()
    if taken:
        times = exif.get_ifd(0x8769)
        times[0x9003] = taken
        if zone:
            times[0x9011] = zone
    to = io.BytesIO()
    im.save(to, "JPEG", quality=70, **({"exif": exif} if taken else {}))
    return to.getvalue()


# Facebook ----------------------------------------------------------------

def broken(value):
    """Facebook writes every byte of a text as a character of its own."""
    if isinstance(value, str):
        return value.encode().decode("latin-1")
    if isinstance(value, list):
        return [broken(v) for v in value]
    if isinstance(value, dict):
        return {k: broken(v) for k, v in value.items()}
    return value


def ms(day, minute=0):
    return int(when(day, minute).timestamp() * 1000)


me, lan, minh, thu = "Nam Ví Dụ", "Lan Ví Dụ", "Minh Mẫu", "Thu Mẫu"
box = "your_facebook_activity/messages/"


def conversation(folder, title, people, said):
    all = [{"sender_name": who, "timestamp_ms": t, **more, "is_geoblocked_for_viewer": False} for t, who, more in said]
    return broken({"participants": [{"name": n} for n in people], "messages": sorted(all, key=lambda m: -m["timestamp_ms"]), "title": title,
                   "is_still_participant": True, "thread_path": folder, "magic_words": []})


def says(text, **more):
    return {"content": text, **more}


def picture_at(uri, t):
    return [{"uri": uri, "creation_timestamp": t // 1000}]


lines = """Tối nay bạn tập guitar không?|Có, mình đang tập bài mới, hợp âm F khó quá.|Tập đổi từ C sang F chậm thôi, bấm nhẹ tay.
Mình gửi bạn bản tab nhé.|Cảm ơn! Bài này chơi nhịp mấy?|Nhịp 6/8, nghe trước vài lần đã.
Dây đàn của mình cũ rồi, nên thay loại nào?|Dây 10-47 cho dễ bấm.|Ok, cuối tuần mình đi mua.
Hôm nay học đến đâu rồi?|Mới xong chương trục, còn ổ lăn.|Cố lên, tuần sau thi rồi."""
rows = [r.split("|") for r in lines.split("\n")]
long_talk = []
for day in range(1, 25):
    who = [lan, me, lan] if day % 2 else [me, lan, me]
    for k, text in enumerate(rows[day % len(rows)]):
        long_talk.append((ms(f"2026-11-{day:02} 20:15", 4 * k), who[k], says(text)))
sunset = box + "inbox/lanvidu_1234567890/photos/470000001_n.jpg"
long_talk += [
    (ms("2026-11-24 21:00"), lan, {"photos": picture_at(sunset, ms("2026-11-24 21:00")), "reactions": [{"reaction": "❤", "actor": me}]}),
    (ms("2026-11-25 07:30"), me, says("Đẹp quá! Chụp ở đâu vậy?")),
    (ms("2026-11-25 07:41"), lan, says("Trên đường về quê. [[Chỗ này]] mùa lúa chín còn đẹp hơn.")),
    (ms("2026-11-26 22:10"), lan, {"share": {"link": "https://example.com/tab/bai-moi"}, "content": "Tab đây nhé"}),
    (ms("2026-11-27 19:00"), me, says("Nam called Lan.", call_duration=754)),
]
early = [(ms("2026-10-30 21:02"), lan, says("Chào bạn, mình lấy số của bạn từ lớp guitar.")), (ms("2026-10-30 21:05"), me, says("Chào Lan!"))]
robot = [
    (ms("2026-11-10 19:00"), minh, says("Mọi người ơi, xe chạy lệch trái.")),
    (ms("2026-11-10 19:04"), me, says("Kiểm tra bánh trái trước, rồi mới chỉnh PID.")),
    (ms("2026-11-10 19:20"), thu, says("Bánh trái mòn thật. Mình thay rồi nhé:\n- bánh mới 65 mm\n- siết lại ốc")),
    (ms("2026-11-10 19:22"), minh, {"photos": picture_at(box + "inbox/nhomdoanrobot_998877665/photos/470000002_n.jpg", ms("2026-11-10 19:22"))}),
    (ms("2026-12-02 08:00"), thu, says("Báo cáo nộp thứ sáu, ai viết phần cảm biến?")),
    (ms("2026-12-02 08:15"), me, says("Để mình.", reactions=[{"reaction": "👍", "actor": thu}, {"reaction": "👍", "actor": minh}])),
]
wedding = "your_facebook_activity/posts/media/Chuyendihe_55/470000003_n.jpg"
first_half = {
    "personal_information/profile_information/profile_information.json": broken({"profile_v2": {"name": {"full_name": me, "first_name": "Nam", "last_name": "Dụ"}}}),
    box + "inbox/lanvidu_1234567890/message_1.json": conversation("inbox/lanvidu_1234567890", lan, [lan, me], early + long_talk),
    box + "inbox/nhomdoanrobot_998877665/message_1.json": conversation("inbox/nhomdoanrobot_998877665", "Nhóm đồ án: robot", [minh, thu, me], robot),
    box + "message_requests/shopla_443322/message_1.json": conversation(
        "message_requests/shopla_443322", "Shop Lạ Mẫu", ["Shop Lạ Mẫu", me], [(ms("2026-12-11 03:00"), "Shop Lạ Mẫu", says("Chào anh/chị, bên em đang giảm giá."))]),
}
second_half = {
    sunset: scene(1),
    box + "inbox/nhomdoanrobot_998877665/photos/470000002_n.jpg": scene(2),
    wedding: scene(3),
    "your_facebook_activity/posts/album/0.json": broken({"name": "Chuyến đi hè", "photos": [
        {"uri": wedding, "creation_timestamp": ms("2026-08-02 20:00") // 1000, "title": "Chuyến đi hè", "description": "Đồi cát lúc sáng sớm",
         "media_metadata": {"photo_metadata": {"exif_data": [{"taken_timestamp": ms("2026-07-30 05:40") // 1000}]}}}]}),
    "your_facebook_activity/posts/your_posts__check_ins__photos_and_videos_1.json": broken([
        {"timestamp": ms("2026-09-05 08:00") // 1000, "data": [{"post": "Năm học mới, đặt mục tiêu học đều mỗi ngày."}], "title": "Nam Ví Dụ updated his status."},
        {"timestamp": ms("2026-12-01 18:30") // 1000, "data": [{"post": "Robot của nhóm chạy hết đường đua rồi!"}]}]),
    "your_facebook_activity/comments_and_reactions/comments.json": broken({"comments_v2": []}),
}
write_zip("facebook export part 1.zip", first_half)
write_zip("facebook export part 2.zip", second_half)
secret = [(ms("2026-11-27 19:20"), lan, "Từ giờ nhắn ở đây nhé, có mã hoá."), (ms("2026-12-03 20:00"), me, "Ok. Thứ bảy gặp ở quán cũ?"), (ms("2026-12-03 20:02"), lan, "Ừ, 9 giờ sáng.")]
write_zip("messenger encrypted chats.zip", {"Lan Ví Dụ_4.json": {
    "participants": [lan, me], "threadName": lan + "_4", "messages": [
        {"isUnsent": False, "media": [], "reactions": [], "senderName": who, "text": text, "timestamp": t, "type": "text"} for t, who, text in secret]}})


# Photos of a phone ---------------------------------------------------------

phone = out / "Phone photos"
(phone / "Backup").mkdir(parents=True)
beach = scene(4, "2026:07:29 17:52:10", "+07:00")
for name, data in {
    "IMG_4711.jpg": beach,
    "Backup/IMG_4711 (1).jpg": beach,
    "IMG_20261205_101112.jpg": scene(5),
    "IMG-20261206-WA0003.jpg": scene(6, size=(420, 640)),
    "PXL_20261205_031500123.jpg": scene(7, "2026:12:05 10:15:00"),
    "scan.jpg": scene(8),
}.items():
    (phone / name).write_bytes(data)
(out / "READ ME FIRST.txt").write_text("These chats, people and photos are made up. They only show what the program does.\r\n", encoding="utf-8")
print(*sorted(p.relative_to(out).as_posix() for p in out.rglob("*") if p.is_file()), sep="\n")

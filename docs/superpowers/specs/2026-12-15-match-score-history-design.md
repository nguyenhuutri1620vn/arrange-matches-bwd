# Ghi tỉ số và lịch sử trận (giai đoạn 1)

Host duyệt 2026-12-15.

## Ý định

Host muốn ghi tỉ số từng trận và xem lại lịch sử trận, làm nền dữ liệu cho
giai đoạn 2 (dùng tỉ số + level để ghép đội tốt hơn). Giai đoạn 1 chỉ ghi và
hiển thị, không đổi thuật toán ghép trận.

## Mục tiêu / không làm

- Mục tiêu: nhập, sửa tỉ số trận đã kết thúc; xem lịch sử trận theo buổi và
  theo người chơi (thắng/thua khi có tỉ số).
- Không làm: tính phong độ, gợi ý đổi level, ELO, đổi `matchmaking`.
- Anti-goal: làm chậm thao tác "Kết thúc trận" (giữ một chạm + hoàn tác 5 giây).

## Cách đã cân nhắc

1. **Nhập sau khi kết thúc (chọn).** Kết thúc trận như cũ; nhập/sửa tỉ số từ
   danh sách trận của buổi. Không đụng luồng hoàn tác.
2. Bắt nhập lúc bấm "Kết thúc trận": chậm host, vướng luồng hoàn tác trì hoãn.
3. Bảng riêng `match_scores` nhiều ván: thừa với sân phong trào đánh một ván.

## Thiết kế

- Migration `0004`: `matches.score_a`, `matches.score_b` INTEGER NULL. Cả hai
  cùng NULL hoặc cùng có giá trị.
- `domain`: `MatchScore{A, B int}`, `Validate()` 0..99, không hòa; lỗi
  `ErrInvalidScore`, `ErrMatchNotFinished`.
- `session.SetScore(ctx, matchID, *MatchScore)`: chỉ trận `FINISHED`, nil để
  xóa tỉ số; được sửa cả khi buổi đã kết thúc (tỉ số không ảnh hưởng tiền,
  số trận hay ghép trận).
- `session.SessionMatches(ctx, sessionID)`: trận `FINISHED` của buổi, mới
  nhất trước, kèm tên/giới tính/level người chơi.
- `session.PlayerMatches(ctx, playerID)`: trận `FINISHED` của một người qua
  các buổi, kèm kết quả thắng/thua/chưa có tỉ số và tổng thắng/thua.
- API: `PUT /api/matches/{id}/score`, `GET /api/sessions/{id}/matches`,
  `GET /api/players/{id}/matches`.
- Web: trang buổi có mục "Lịch sử trận" (sân, giờ, hai đội, tỉ số, nút
  nhập/sửa); trang người chơi có lịch sử của từng người.

## Để người dựng tự quyết

Bố cục chi tiết của form nhập tỉ số, cách hiển thị thời gian (giờ VN).

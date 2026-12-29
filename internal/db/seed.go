package db

import "database/sql"

func seedStarterMenuTx(tx *sql.Tx, now string) error {
	cats := []struct {
		name  string
		order int
		items []struct {
			name  string
			desc  string
			price int64
		}
	}{
		{
			name:  "اسپرسو بار",
			order: 1,
			items: []struct {
				name, desc string
				price      int64
			}{
				{"اسپرسو سینگل", "دبل یا سینگل برشته‌کاری مدیوم", 85000},
				{"اسپرسو دبل", "عصاره‌گیری تازه‌ی دانه عربیکا", 105000},
				{"آمریکانو", "اسپرسو دبل با آب داغ فیلترشده", 115000},
				{"لاته کلاسیک", "اسپرسو و شیر بخاردهی شده مخملی", 145000},
				{"کاپوچینو", "تعادل کلاسیک اسپرسو، شیر و فوم", 140000},
				{"موکا", "اسپرسو، شکلات تلخ دست‌ساز و شیر", 165000},
			},
		},
		{
			name:  "نوشیدنی‌های سرد",
			order: 2,
			items: []struct {
				name, desc string
				price      int64
			}{
				{"آیس لاته", "لاته خنک روی یخ کریستالی", 155000},
				{"آیس آمریکانو", "طعم شفاف و خنک اسپرسو", 125000},
				{"کلد برو", "دم‌آوری سرد ۱۶ ساعته", 175000},
				{"لیموناد نعنا", "آبلیموی تازه، نعنا و سودا", 120000},
			},
		},
		{
			name:  "دم‌نوش و چای",
			order: 3,
			items: []struct {
				name, desc string
				price      int64
			}{
				{"چای سیاه ایرانی", "قوری تک‌نفره با نبات زعفرانی", 95000},
				{"چای ماسالا", "ادویه‌ی گرم با شیر تازه", 155000},
				{"دم‌نوش بابونه", "آرام‌بخش و معطر با عسل طبیعی", 115000},
			},
		},
		{
			name:  "کیک و دسر",
			order: 4,
			items: []struct {
				name, desc string
				price      int64
			}{
				{"تیرامیسو", "ماسکارپونه ایتالیایی با سس اسپرسو", 195000},
				{"چیزکیک سن سباستین", "پخته‌شده با سس شکلات گرم", 215000},
				{"کروسان کره‌ای", "پخت روز، ترد و لایه‌ای", 110000},
			},
		},
	}

	for _, c := range cats {
		res, err := tx.Exec(`INSERT INTO categories(name, sort_order, active) VALUES(?,?,1)`, c.name, c.order)
		if err != nil {
			return err
		}
		catID, _ := res.LastInsertId()
		for idx, it := range c.items {
			if _, err := tx.Exec(`
INSERT INTO menu_items(category_id, name, description, price, image_file, available, sort_order, created_at)
VALUES(?,?,?,?,'',1,?,?)
`, catID, it.name, it.desc, it.price, idx+1, now); err != nil {
				return err
			}
		}
	}
	return nil
}

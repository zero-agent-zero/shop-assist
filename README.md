# Shop Assist

شاپ اسیست ابزار فارسی اسمبل کامپیوتر است. می‌توانید قطعات را از کاتالوگ انتخاب کنید یا دستی وارد کنید، سوکت و نسل رم را بررسی کنید و جمع قیمت را به تومان ببینید. ساخت پیش‌نویس برای مهمان باز است. ورود با موبایل امکان ذخیره، بازکردن، ویرایش و حذف بیلدهای خصوصی را فراهم می‌کند.

## اجرا در محیط آزمایشی

به Docker و Docker Compose نیاز دارید. از `.env.example` یک کپی به نام `.env` بگیرید. گذرواژهٔ PostgreSQL را در `POSTGRES_PASSWORD` و `DATABASE_URL` یکسان تنظیم کنید. برای هرکدام از گذرواژه و `OTP_SECRET` می‌توانید جداگانه `openssl rand -hex 32` اجرا کنید.

```sh
docker compose build app
docker compose run --rm app migrate
docker compose up -d --wait
```

با تنظیم نمونه، برنامه روی پورت ۳۰۰۰ فعال می‌شود. در استیجینگ محدود، کد تأیید روی صفحهٔ ورود نمایش داده می‌شود. استقرار عملیاتی به اتصال پنل پیامک ایران و آزمون دریافت واقعی کد نیاز دارد. [برنامه در localhost](http://127.0.0.1:3000)

## توسعه و آزمون

Go 1.26 و Node.js 24 برای توسعهٔ محلی استفاده می‌شوند. اسکریپت ساخت ابتدا TypeScript را بررسی می‌کند. خروجی React داخل باینری Go تعبیه می‌شود.

```sh
npm ci --prefix web
npm run build --prefix web
go test ./...
```

آزمون‌های PostgreSQL را با `TEST_DATABASE_URL` روی یک دیتابیس آزمایشی با مجوز ایجاد schema اجرا کنید. پس از بالا آوردن استیجینگ، برای آزمون مرورگر Chromium را نصب کنید و تست‌ها را اجرا کنید.

```sh
(cd web && npx playwright install chromium)
npm run test:e2e --prefix web
```

[راهنمای استقرار و بازیابی](docs/deployment.md) · [سند طراحی](docs/superpowers/specs/2026-12-04-shop-assist-design.md) · [پلن انتشار اول](docs/superpowers/plans/2026-12-04-shop-assist.md)

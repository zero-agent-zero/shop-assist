export function Landing() {
  return (
    <>
      <section className="hero" aria-labelledby="hero-title">
        <div className="hero-copy">
          <p className="eyebrow"><span aria-hidden="true" /> ابزار اسمبل کامپیوتر</p>
          <h1 id="hero-title">کامپیوترت را <em>قطعه‌به‌قطعه</em> بساز</h1>
          <p className="hero-description">
            قطعاتت را از کاتالوگ یا به‌صورت دستی اضافه کن، سازگاری سوکت و رم را بررسی کن و هزینهٔ بیلدت را به تومان ببین.
          </p>
          <div className="hero-actions">
            <a className="button primary" href="/builder">شروع اسمبل <span aria-hidden="true">←</span></a>
            <a className="text-link" href="/profile">رفتن به بیلدهای ذخیره‌شده</a>
          </div>
        </div>
        <div className="hero-media">
          <img src="/images/graphite-pc.webp" width="1260" height="840" alt="کیس مشکی کامپیوتر با پنل شیشه‌ای و نور فیروزه‌ای فن‌ها" fetchPriority="high" />
        </div>
      </section>
      <section className="landing-details" aria-label="امکانات ابزار اسمبل">
        <article>
          <span className="feature-mark" aria-hidden="true">⊞</span>
          <div><h2>انتخاب آزاد قطعات</h2><p>از کاتالوگ انتخاب کن یا قطعهٔ خودت را وارد کن.</p></div>
        </article>
        <article>
          <span className="feature-mark" aria-hidden="true">⇄</span>
          <div><h2>بررسی سازگاری</h2><p>تطابق سوکت پردازنده و نسل رم را بررسی کن.</p></div>
        </article>
        <article>
          <span className="feature-mark" aria-hidden="true">∑</span>
          <div><h2>بودجه و بیلدهای خصوصی</h2><p>قیمت‌ها را به تومان وارد کن و بیلدت را در حساب خودت نگه دار.</p></div>
        </article>
      </section>
    </>
  )
}

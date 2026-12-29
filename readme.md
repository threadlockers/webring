# threadlocked

a dead simple [webring](https://en.wikipedia.org/wiki/Webring) server for threadlocked. join our discord server to meet cool engineers and hackers :p  

apply via mailing to join[at]threadlocked.xyz <3

## how to join the webring?

The ring lists personal websites represented in the
[community blogroll](https://threadlocked.xyz/blogroll/). Use one entry per site,
link to its homepage, and combine addresses that redirect to the same site.
Company and organization blogs do not become ring members. Tweet links, Hacker
News discussions, Codeberg files, and LessWrong posts do not add those shared
platforms to the ring. Keep all sites in one shuffle with equal
priority.

pull requests are restricted to users with write access only - please ping the admins in the [#webring](https://discord.com/channels/1463893045731921934/1510847098738704494) channel of the discord server to get yourself added into the webring. 

Once your work is in the blogroll, append your site's entry to
[`webring.json`](./webring.json) and open a pr:

```json
{
  "name": "your-name",
  "gh": "your-github-username",
  "url": "https://your-site.com"
}
```

To show your site's icon in the directory, add its favicon named after the
hostname, such as `assets/favicons/your-site.com.ico`. Any image format works.
Sites without one get a generic link icon.

Once your site's backlink is verified, `https://<name>.seggs.lol` redirects to it.

## who participates in the ring?

Every blogroll domain stays in the directory. Only sites with a currently
verified homepage backlink appear in the member APIs and previous, next, and
random navigation. Other sites get a grey `(ring link not updated)` note beside
their domain and remain available as direct links in the directory.

A visible link to `https://ring.seggs.lol/`, its random route, or its
previous/next routes qualifies. A general community link to
`https://threadlocked.xyz/` does not count as a webring link. Previous/next
links must use the site's exact `name` from `webring.json`. Individual articles
do not need a widget; the checker visits each site's main homepage. Hidden
links, comments, and code examples do not count.

The checker runs daily and on pushes to `main`. Two successful homepage loads
without a backlink add the note and exclude the site from the APIs and navigation.
Restoring the link clears the note and restores participation on the next check.
If a homepage is unavailable or blocks the checker, a previous verification
remains valid for at most 72 hours after its last success. Unverified or expired
checks show the note and exclude the site from the APIs and navigation.

`GET /webring` and `GET /webring/active` return only verified participants.
Previous and next links skip unverified destinations, even when starting from
an unverified site. Random selects only verified participants. Navigation
returns HTTP 503 when none are eligible, and unverified site aliases return 404.
Verification is saved in `verification.json` and deployed automatically. The
page and APIs check expiry on each request so that labels and participation stay current.

## how to add prev / next / random to your site?

the base url for the server is `https://ring.seggs.lol`. to add previous/next/random buttons to your site, use the following html snippet:

```html
<!-- Put this on your main homepage. Replace "your-name" with your exact name. -->
<a href="https://threadlocked.xyz/">threadlocked</a>
<a href="https://ring.seggs.lol/redirect?from=your-name&dir=prev">
  ← previous site
</a>

<a href="https://ring.seggs.lol/random">
  random site
</a>

<a href="https://ring.seggs.lol/redirect?from=your-name&dir=next">
  next site →
</a>
```

## badges

credits to [@nithitsuki](https://github.com/nithitsuki) for making these 88x31 badges

<img width="88" height="31" alt="image" src="https://github.com/user-attachments/assets/86fc434f-8b29-4628-b0a3-33cdf4d487c0" />

<img width="88" height="31" alt="image" src="https://github.com/user-attachments/assets/f4bd0e19-e15e-46ce-9505-2a373f579a73" />

## local development

Use Go 1.26.3 or newer. Start a local preview with:

```sh
go run .
```

Open `http://127.0.0.1:8080`. The preview uses the same routes and embedded
assets as the Cloudflare Worker. Check the ring and page rendering with:

```sh
go test ./...
```

For the Worker build and preview, install Node.js and pnpm, then run:

```sh
pnpm install --frozen-lockfile
pnpm run build
pnpm run dev
```

To check homepage backlinks locally:

```sh
pnpm exec playwright install chromium
pnpm run test:links
pnpm run check-links
```

The check updates `verification.json`. Pushes to `main` and the daily GitHub
Actions schedule run the browser checks, save the verification, test the
routes, build the Worker, and deploy it to Cloudflare. The workflow can also
be run manually.

## site style and member order

The directory, update list, and posts share `style.css`. Its base styles match
[threadlocked.xyz](https://threadlocked.xyz/): Georgia at 17px, a 640px reading
column, a light gray background, and blue underlined links. The favicon and
webring badges are served from `assets/`.

The directory works without JavaScript. With JavaScript, it shuffles all members
equally in one list.
Links display the site's domain. A homepage path is allowed when the domain root
does not serve the site (for example, Mooofin's `/portfolio/index.html`).
Previous and next links follow `webring.json`, skipping unverified destinations.
The display shuffle does not change that order. Random gives every verified site
the same chance.

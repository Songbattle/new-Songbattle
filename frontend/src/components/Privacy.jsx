import { useEffect, useRef } from 'react'
import { useAds } from '../utils/ads'

function Privacy() {
  const { unit: adsOn } = useAds()
  const adsRef = useRef(null)

  // The section appears only after the settings are loaded, too late for the browser to jump to it
  useEffect(() => {
    if (adsOn && window.location.hash === '#ads') adsRef.current?.scrollIntoView()
  }, [adsOn])

  return (
    <main className="privacy-page">
      <div className="privacy-container">
        <h1>Privacy Policy</h1>
        <p className="privacy-date">Last updated: January 2, 2027</p>
        
        <section className="privacy-section">
          <h2>Data Collection</h2>
          <p>
            Songbattle does not require an account and does not collect personal
            user data such as names, email addresses, or listening history. You do not
            need to log in.
          </p>
        </section>

        <section className="privacy-section">
          <h2>Music Data</h2>
          <p>
            All music data is retrieved through a single server-side connection
            operated by the site owner. Your own accounts are never accessed. Search
            terms and album links you enter are sent through our server
            to fetch the matching music data. To send fewer requests to Spotify, the
            server keeps search results for about one hour and album data for about
            six hours in memory, without any information about who asked for them.
            The album suggestions and the highlighted albums on the start page
            can depend on the language your browser asks for; we do not store it.
          </p>
        </section>

        <section className="privacy-section">
          <h2>Local Storage in Your Browser</h2>
          <p>
            Your battle progress (e.g. votes, current position, and scores) is saved
            in your browser's local storage so you can continue where you left off.
            This data stays on your device and is not sent to our server. You can
            delete it at any time by clearing your browser's site data.
          </p>
        </section>

        <section className="privacy-section">
          <h2>Generated Images</h2>
          <p>
            When you generate a results image, the image (including the title and
            the ranked items) is stored on our server for up to 30 days so you can
            share and access it. After that, it is automatically deleted. The image
            link is hard to guess but publicly accessible to anyone who has it.
          </p>
          <p>
            When an image is generated, a notification containing its title, number
            of items, and link is sent to a private Discord channel used by the site
            operator for monitoring. Please do not enter personal information as a
            title.
          </p>
        </section>

        <section className="privacy-section">
          <h2>Statistics</h2>
          <p>
            We count how many battles are finished: a total, one number per hour for
            the last 24 hours, and one number per day for the last 30 days. These
            counts contain no IP addresses, albums, votes, or other information about
            you. They are shown on our{' '}
            <a href="/stats" className="privacy-link">statistics page</a>.
          </p>
        </section>

        <section className="privacy-section">
          <h2>Cookies</h2>
          <p>
            Songbattle does not set its own tracking cookies
            {adsOn
              ? '. Google sets advertising cookies, but only if you accept ads (see "Advertising"). '
              : ', and we do not use advertising. '}
            Only the site operator's admin login uses its own cookie.
            Third-party services such as Cloudflare and the Spotify player may set
            cookies (see below).
          </p>
        </section>

        {adsOn && (
          <section className="privacy-section" id="ads" ref={adsRef}>
            <h2>Advertising</h2>
            <p>
              We use Google AdSense to show an ad below the search on the start
              page. In the European Economic Area, its provider is Google Ireland
              Limited. Ads are only loaded if you accept them (your consent, Art.
              6(1)(a) GDPR). If you decline or do not answer, nothing is loaded from
              Google's ad service.
            </p>
            <p>
              If you accept, Google and other third-party vendors store and read
              cookies on your device. They receive your IP address and technical
              data such as your browser type and the page you visit. We ask Google
              for non-personalized ads only. According to Google, these are chosen
              by the content of the page and your approximate location, not by your
              past behavior, and the cookies are used to limit how often you see an
              ad and for combined reports on ads. They are also used against fraud
              and abuse. Google may process the data outside the European Union, for
              example in the United States.
            </p>
            <p>
              Your browser's local storage keeps your choice and when you made it,
              so that we do not have to ask each time. We ask again after about six
              months. You can change your choice at any time with "Ad settings" at
              the bottom of every page. The page then reloads without ads, and we
              delete the cookies Google has set for our site. You can delete cookies
              of other sites, such as doubleclick.net, in your browser.
            </p>
            <p>
              Please refer to{' '}
              <a
                href="https://policies.google.com/technologies/partner-sites"
                target="_blank"
                rel="noopener noreferrer"
                className="privacy-link"
              >
                how Google uses data from sites that use its services
              </a>
              ,{' '}
              <a
                href="https://support.google.com/adsense/answer/9012903"
                target="_blank"
                rel="noopener noreferrer"
                className="privacy-link"
              >
                Google's ad partners
              </a>{' '}
              and your{' '}
              <a
                href="https://www.google.com/settings/ads"
                target="_blank"
                rel="noopener noreferrer"
                className="privacy-link"
              >
                Google Ads Settings
              </a>.
            </p>
          </section>
        )}

        <section className="privacy-section">
          <h2>Server Logs</h2>
          <p>
            Our server and hosting infrastructure may temporarily log technical
            information such as IP address, request time, and requested URL for
            security and troubleshooting. This data is not used to identify or track
            individual users.
          </p>
          <p>
            To protect the service from overload, our server limits how many
            requests can be sent from one IP address. It does not store
            the address itself for this, but a code computed from it with a random
            secret key (keyed hash) and a time value. Both stay in memory only,
            usually for a minute or two and at most about six, and are not written
            to disk or combined with what you searched for or ranked. The key is
            replaced whenever the server restarts.
          </p>
        </section>

        <section className="privacy-section">
          <h2>Third-Party Services</h2>
          <p>
            Songbattle displays music data, including album information, track
            details, and cover images, supplied by third-party music services.
            Album artwork and other visual content remain the property of their
            respective copyright holders.
          </p>
        </section>

        <section className="privacy-section">
          <h2>Spotify Player and Cover Images</h2>
          <p>
            Album covers are loaded directly from Spotify's servers, also in the
            album list on the start page. Embedded Spotify players for the songs
            are only loaded from open.spotify.com after you click "Load Spotify
            players". In both cases your browser connects to Spotify, so Spotify
            receives your IP address and technical data such as your browser type.
          </p>
          <p>
            Your click applies to all players until you reload or close the page. We
            do not store it, so you will be asked again next time. Voting also works
            without the players.
          </p>
          <p>
            Spotify may also set cookies or use similar technologies through the
            player, and may link its use to your Spotify account if you are logged
            in there. We have no access to this data. Please refer to{' '}
            <a
              href="https://www.spotify.com/legal/privacy-policy/"
              target="_blank"
              rel="noopener noreferrer"
              className="privacy-link"
            >
              Spotify's Privacy Policy
            </a>{' '}
            and{' '}
            <a
              href="https://www.spotify.com/legal/cookies-policy/"
              target="_blank"
              rel="noopener noreferrer"
              className="privacy-link"
            >
              Cookie Policy
            </a>{' '}
            for more information.
          </p>
        </section>

        <section className="privacy-section">
          <h2>Cloudflare</h2>
          <p>
            This application uses Cloudflare's services for security, performance,
            and DDoS protection. All requests to this site pass through Cloudflare,
            which processes your IP address and other technical data. To tell bots
            from real visitors, Cloudflare runs a script in your browser and sets the
            cookie cf_clearance, which can be stored for up to one year.
          </p>
          <p>
            We also use Cloudflare Web Analytics to see how often the site is visited
            and how fast it loads. For this, a script from
            static.cloudflareinsights.com may be loaded, which sends data such as the
            page visited, the referring page, browser type, and loading times to
            Cloudflare. According to Cloudflare, it does not use cookies or local
            storage and does not track individual visitors. Please refer to{' '}
            <a 
              href="https://www.cloudflare.com/privacypolicy/" 
              target="_blank" 
              rel="noopener noreferrer"
              className="privacy-link"
            >
              Cloudflare's Privacy Policy
            </a>{' '}
            for more information about their data handling practices.
          </p>
        </section>

        <section className="privacy-section">
          <h2>Bot Check on the Imprint Page</h2>
          <p>
            To protect the operator's contact details from automated collection, the
            imprint page can use Cloudflare Turnstile. When you open that page, a
            script from challenges.cloudflare.com checks whether you are a bot. For
            this, Cloudflare processes technical data such as your IP address, TLS
            fingerprint, and browser type, and also uses it to improve its bot
            detection. Our server only sends Cloudflare the result code of the check
            to confirm it. Turnstile is not loaded on any other page. Please refer to
            Cloudflare's{' '}
            <a
              href="https://www.cloudflare.com/turnstile-privacy-policy/"
              target="_blank"
              rel="noopener noreferrer"
              className="privacy-link"
            >
              Turnstile Privacy Addendum
            </a>{' '}
            for more information.
          </p>
        </section>

        <section className="privacy-section">
          <h2>Contact</h2>
          <p>
            If you have any questions about this Privacy Policy, please visit our{' '}
            <a 
              href="https://github.com/Songbattle/new-Songbattle" 
              target="_blank" 
              rel="noopener noreferrer"
              className="privacy-link"
            >
              GitHub repository
            </a>.
          </p>
        </section>

        <div className="privacy-back">
          <a href="/" className="ghost">Back to Home</a>
        </div>
      </div>
    </main>
  )
}

export default Privacy

import ReactMarkdown from "react-markdown";
export default function Markdown({ body }: { body: string }) {
  return (
    <div className="noteMarkdown">
      <ReactMarkdown
        skipHtml
        components={{
          img: ({ alt }) => (alt ? <em>{alt}</em> : null),
          a: ({ href, children }) =>
            href && /^(?:https?:\/\/|\/(?!\/))/.test(href) ? (
              <a href={href} rel="noreferrer nofollow">
                {children}
              </a>
            ) : (
              <span>{children}</span>
            ),
        }}
      >
        {body}
      </ReactMarkdown>
    </div>
  );
}

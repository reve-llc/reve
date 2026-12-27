"""Exercise only the test route on an operator-approved Reve endpoint."""

import getpass
import hashlib
import hmac
import http.client
import secrets
import urllib.parse
import uuid


def main():
    url = urllib.parse.urlsplit(input("Reve relay endpoint from Booking email: "))
    prefix = "/api/v1/booking/email/"
    connection = str(uuid.UUID(url.path.removeprefix(prefix)))
    if (url.path != prefix + connection or not url.hostname or url.username
            or url.password or url.query or url.fragment):
        raise SystemExit("Use the exact endpoint shown in Booking email.")
    if url.scheme == "https":
        client = http.client.HTTPSConnection(url.hostname, url.port, timeout=15)
    elif url.scheme == "http" and url.hostname in {"localhost", "127.0.0.1", "::1"}:
        client = http.client.HTTPConnection(url.hostname, url.port, timeout=15)
    else:
        raise SystemExit("Use HTTPS or the local pilot.")
    channel = input("Channel key: ")
    account = input("External account ID: ")
    address = input("Forwarding address: ")
    sender = input("Approved sender: ")
    bearer = getpass.getpass("Private bearer: ")
    key = getpass.getpass("Operator signing key: ")
    envelope = "\n".join(["reve-mail-v1", connection, channel, account,
                          address, sender, "test", ""]).encode()
    body = (f"From: {sender}\r\nMessage-ID: <{secrets.token_hex(16)}@example.test>"
            "\r\nContent-Type: text/plain\r\n\r\nReve forwarding test").encode()
    signature = hmac.new(key.encode(), envelope + body, hashlib.sha256).hexdigest()
    client.request("POST", url.path, body, {
        "Content-Type": "message/rfc822", "Authorization": "Bearer " + bearer,
        "X-Reve-Verified-From": sender, "X-Reve-Recipient": address,
        "X-Reve-Origin": "test", "X-Reve-Signature": signature,
    })
    status = client.getresponse().status
    client.close()
    if status != 202:
        raise SystemExit(f"HTTP {status}. Check the account, sender, address and both keys.")
    print("Refresh notifications and check the test time in Booking email.")


if __name__ == "__main__":
    main()

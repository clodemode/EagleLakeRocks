Feature: The site limits password guesses, tells browsers what to refuse and runs without root
  Checked by protection_test.go with the Go standard library only, one test per
  scenario.

  Scenario: Ten wrong passwords close sign-in to that address for fifteen minutes
    Given ten wrong passwords from one address
    When the right password is sent from that address
    Then it answers 429 and says when to try again
    And another address can still sign in
    And fifteen minutes later the first address can sign in

  Scenario: Guesses sent at the same moment are all counted
    When fifty wrong passwords arrive from one address at once
    Then no more than ten are checked

  Scenario: One home network counts as one address
    Given ten wrong passwords from different IPv6 addresses of one network
    Then the next address of that network is refused
    And an address of another network is not

  Scenario: Signing in clears the count
    Given nine wrong passwords and then the right one
    When nine more wrong passwords and then the right one are sent
    Then sign-in still works

  Scenario: Every answer carries the security headers, and no page needs an inline script
    When a page, a download, a static file, a refusal and a missing page are opened
    Then each carries the security headers
    And no page holds an inline script or an inline event handler

  Scenario: The server gives up root and still saves to a volume that root owns
    Given a data directory and database owned by root
    When the server starts as root
    Then it runs as another user and holds no other group
    And a rock is saved and read back

Feature: Intraday chart pattern entries

  Scenario Outline: A confirmed breakout is detected
    Given today's candles form a <pattern>
    When the last candle closes beyond the pattern boundary
    Then a <side> signal is raised with a stop on the invalidation side

    Examples:
      | pattern             | side |
      | bull flag           | BUY  |
      | bear flag           | SELL |
      | ascending triangle  | BUY  |
      | descending triangle | SELL |
      | double bottom       | BUY  |
      | double top          | SELL |

  Scenario: No entry before the breakout
    Given today's candles form any of the patterns above
    When the last candle has not closed beyond the boundary
    Then no signal is raised

  Scenario: Breakout volume is too low
    Given the average volume of the previous 20 candles is 100
    When the breakout candle has volume 149
    Then the volume is not confirmed
    But volume 150 is confirmed
